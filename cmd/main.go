package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pzx521521/qdapi"
	"github.com/pzx521521/qdapi/sign"
)

func main() {
	configPath := flag.String("config", "./config.json", "配置文件路径")
	taskFlag := flag.String("task", "", "覆盖任务类型，逗号分隔：1宝箱 2每日8任务 3看视频 4更多任务 5阅读页广告任务")
	checkOnly := flag.Bool("check", false, "只做体检（凭据/签名/签到状态/任务清单），不执行任务")
	interval := flag.Int("interval", 15, "每个任务之间的间隔秒数")
	proxy := flag.Bool("proxy", false, "强制走本机 8888 抓包代理")
	legacy := flag.Bool("legacy", true, "表单参数拼进 URL query（服务端签名校验只认这种形态）")
	verbose := flag.Bool("v", false, "打印解密后的签名分段")
	flag.Parse()

	log.SetFlags(log.LstdFlags)

	qdapi.SleepInterval = time.Duration(*interval) * time.Second

	configs, err := qdapi.LoadConfigFromJSON(*configPath)
	if err != nil {
		fmt.Printf("读取配置失败: %v\n请检查 %s 里的 QDInfo/SdkSign/ywkey/ywguid 是否是最新抓包\n", err, *configPath)
		os.Exit(2)
	}
	if *taskFlag != "" {
		tts, err := parseTasks(*taskFlag)
		if err != nil {
			fmt.Println(err)
			os.Exit(2)
		}
		for i := range configs {
			configs[i].TaskType = tts
		}
	}

	cli := qdapi.GetInsecureClient()
	if *proxy || runtime.GOOS == "darwin" {
		cli = qdapi.GetProxyClient()
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	failed := 0
	for i := range configs {
		wg.Add(1)
		cfg := configs[i]
		idx := i + 1
		go func() {
			defer wg.Done()
			if err := run(cli, cfg, idx, *checkOnly, *verbose, *legacy); err != nil {
				log.Printf("[账号%d] 失败: %v", idx, err)
				mu.Lock()
				failed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	log.Printf("全部账号处理完毕：成功 %d / 失败 %d / 共 %d", len(configs)-failed, failed, len(configs))
	if failed > 0 {
		os.Exit(1)
	}
}

func run(cli *http.Client, cfg qdapi.QiDianApiConfig, idx int, checkOnly, verbose, legacy bool) error {
	meta, err := sign.NewMeta(cfg.QdInfo, cfg.SdkSign)
	if err != nil {
		return fmt.Errorf("QDInfo/SDKSign 解析失败: %w", err)
	}
	if verbose {
		log.Printf("[账号%d] 签名分段:\n%s", idx, meta.String())
	}
	api := qdapi.NewQiDianApi(meta, cfg.YwKey, cfg.YwGuid)
	api.Cli = cli
	api.LegacyQuery = legacy

	// 1. 连通性 + 凭据有效性
	if err := api.Ping(); err != nil {
		return fmt.Errorf("凭据已失效或签名不匹配: %w", err)
	}
	log.Printf("[账号%d] 凭据有效，用户: %s（App版本 %s）", idx, api.NickName, meta.AppVersion())

	// 2. 签到状态
	before, err := api.CheckInDetail()
	if err != nil {
		log.Printf("[账号%d] 拉签到详情失败: %v", idx, err)
	} else if before.IsSuccess() {
		log.Printf("[账号%d] 点币余额 %d，章节卡碎片 %d，今日签到状态=%d",
			idx, before.Data.Balance, before.Data.ChapterFragmentBalance, before.Data.TodayCheckInStatus)
		log.Printf("[账号%d] 本周签到: %s", idx, weekDesc(before))
	}

	if checkOnly {
		log.Printf("[账号%d] -check 模式，跳过签到与任务执行", idx)
		return nil
	}

	// 3. 签到（注意风控）
	resp, err := api.CheckIn()
	if err != nil {
		log.Printf("[账号%d] 签到请求失败: %v", idx, err)
	} else if r := resp.Risk(); r.Triggered() {
		log.Printf("[账号%d] ⚠ 签到被风控拦截：需要极验验证码（BanId=%d CaptchaType=%d Gt=%s）。"+
			"请用手机 App 手动签到一次，或重新抓包换 QDInfo。", idx, r.BanId, r.CaptchaType, r.Gt)
	} else if resp.IsSuccess() {
		log.Printf("[账号%d] 签到返回: 昵称=%s 日期=%s", idx, resp.GetNickName(), resp.GetTimeStamp())
	} else {
		log.Printf("[账号%d] 签到失败: Result=%d %s", idx, resp.Result, resp.Message)
	}

	// 4. 任务
	if err := qdapi.DoTask(api, cfg.TaskType...); err != nil {
		log.Printf("[账号%d] 任务执行有错误: %v", idx, err)
	}

	// 5. 收益对比
	after, err := api.CheckInDetail()
	if err != nil || !after.IsSuccess() {
		return nil
	}
	log.Printf("[账号%d] 收益对比: 点币 %d → %d (+%d)，章节卡碎片 %d → %d (+%d)",
		idx, before.Data.Balance, after.Data.Balance, after.Data.Balance-before.Data.Balance,
		before.Data.ChapterFragmentBalance, after.Data.ChapterFragmentBalance,
		after.Data.ChapterFragmentBalance-before.Data.ChapterFragmentBalance)
	return nil
}

func weekDesc(d *qdapi.CheckinDetail) string {
	if d == nil || len(d.Data.CheckInInfoOfCurrentWeek) == 0 {
		return "无数据"
	}
	sb := strings.Builder{}
	for _, w := range d.Data.CheckInInfoOfCurrentWeek {
		mark := "×"
		if w.CheckInStatus != 0 {
			mark = "√"
		}
		sb.WriteString(fmt.Sprintf("%d%s ", w.CheckInDate%100, mark))
	}
	return strings.TrimSpace(sb.String())
}

func parseTasks(s string) ([]qdapi.TaskType, error) {
	out := make([]qdapi.TaskType, 0, 4)
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 1 || n > 5 {
			return nil, fmt.Errorf("任务类型只能是 1-5，收到 %q", part)
		}
		out = append(out, qdapi.TaskType(n))
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("没有解析到任务类型")
	}
	return out, nil
}
