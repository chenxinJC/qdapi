package qdapi

import (
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"
)

type TaskType uint

const heartBeatTime = 30

// SleepInterval 是每个任务之间的间隔，原来写死 15s。
// 调小能快一点，但风控风险上升，默认保持 15s。
var SleepInterval = 15 * time.Second

func defaultLogf(format string, args ...any) { log.Printf(format, args...) }

func Sleep() { time.Sleep(SleepInterval) }

// taskGroup 是去重后的一组任务：同一个 TaskId 在列表里可能出现多次
// （例如每日激励任务的 8 条记录共用同一个 TaskId），按最大可能次数提交，
// 一旦服务端返回空奖励立即停止，避免无意义的重复请求。
type taskGroup struct {
	task  Task
	quota int
}

func groupTasks(list TaskList) []taskGroup {
	order := make([]string, 0, len(list))
	groups := make(map[string]*taskGroup, len(list))
	for _, t := range list {
		if t.TaskId == "" {
			continue
		}
		g, ok := groups[t.TaskId]
		if !ok {
			groups[t.TaskId] = &taskGroup{task: t, quota: 1}
			order = append(order, t.TaskId)
			continue
		}
		g.quota++
		// 保留信息更全的那条（有 Title 的）
		if g.task.Title == "" && t.Title != "" {
			g.task = t
			g.quota++
		}
	}
	out := make([]taskGroup, 0, len(order))
	for _, id := range order {
		out = append(out, *groups[id])
	}
	return out
}

// NotReceived 过滤出"还没领过、且脚本能处理"的任务。
// 语义修正：IsReceived==1 才是已领；IsFinished==1 表示"已完成待领取"，
// 旧代码把 IsFinished==1 直接跳过，等于把到手的奖励丢了。
func NotReceived(taskList TaskList) TaskList {
	out := make(TaskList, 0, len(taskList))
	for _, t := range taskList {
		if t.IsReceived != 0 {
			continue
		}
		if t.TaskId == "" {
			continue
		}
		if IsUnsupportedTask(t.TaskType) {
			continue
		}
		out = append(out, t)
	}
	return out
}

// IsUnsupportedTask 判断任务是否需要跳外部 App/充值，脚本无法完成。
func IsUnsupportedTask(taskType int) bool {
	for _, t := range NotSupportTaskType {
		if t == taskType {
			return true
		}
	}
	return false
}

// collectTasks 把勾选的模块合并成一张任务表。
func collectTasks(adv *AdvMainPage, ttps ...TaskType) TaskList {
	all := TaskList{}
	for _, ttp := range ttps {
		switch ttp {
		case TPSurpriseBenefit:
			s := adv.GetSurpriseBenefit()
			if s == nil || s.TaskId == "" {
				// 宝箱是"每小时一次"的限时入口，空闲时接口直接返回 null。
				// 旧代码在这里对空字符串取 [:1] 直接 panic，整个脚本崩掉。
				continue
			}
			if s.IsFinished != 0 {
				continue
			}
			all = append(all, Task{
				TaskId:     s.TaskId,
				TaskRawId:  s.TaskRawId,
				TaskType:   0,
				Title:      s.Title,
				Desc:       s.Desc,
				IsFinished: s.IsFinished,
				IsReceived: 0,
			})
		case TPDailyBenefit:
			all = append(all, adv.GetDailyBenefitTaskList()...)
		case TPVideoRewardTabTaskList:
			all = append(all, adv.GetVideoRewardTabTaskList(true)...)
		case TPMoreRewardTab:
			all = append(all, adv.GetMoreRewardTabTaskList()...)
		case TPReadingPageTaskList:
			all = append(all, adv.GetReadingPageTaskList()...)
		}
	}
	return all
}

// requiredTimes 计算一个任务需要提交几次：
// 看广告类(TaskType=3/300)按 Total-Process，其余 1 次。
func requiredTimes(t Task) int {
	n := 1
	switch t.TaskType {
	case 3, TPReadingPageTask:
		if t.Total > t.Process {
			n = t.Total - t.Process
		}
	}
	if n < 1 {
		n = 1
	}
	return n
}

// runGroup 反复提交同一个 TaskId，直到拿不到奖励或达到配额。
func runGroup(api *QiDianApi, g taskGroup, need int, stats *Stats) {
	tip := api.TipName()
	quota := g.quota
	if need > quota {
		quota = need
	}
	if quota > 10 {
		quota = 10
	}

	single := func() (*FinishWatch, error) {
		switch g.task.TaskType {
		case TPMoreRewardTabPlayGame, TPMoreRewardTabMoneyGame, TPMoreRewardTabOtherApp,
			TPMoreRewardTabNotify, TPMoreRewardTabNotifyDays, TPMoreRewardTabScore250, TPMoreRewardTabScore260:
			return api.ReceiveTaskReward(g.task.TaskId)
		default:
			return api.FinishWatch(g.task.TaskId)
		}
	}

	for i := 0; i < quota; i++ {
		if i > 0 {
			Sleep()
		}
		resp, err := single()
		if err != nil {
			stats.Fail++
			tip = api.TipName()
			defaultLogf("%s: 任务[%s](%s) 第%d次提交失败: %v", tip, g.task.Name(), g.task.TaskId, i+1, err)
			return
		}
		if resp == nil {
			stats.Fail++
			defaultLogf("%s: 任务[%s](%s) 第%d次返回空", tip, g.task.Name(), g.task.TaskId, i+1)
			return
		}
		if !resp.IsSuccess() {
			if IsUnsupportedTask(g.task.TaskType) {
				stats.Skip++
				defaultLogf("%s: 跳过[%s](%s) 服务端拒绝 Result=%d %s（该任务需要真实客户端行为，脚本做不了）",
					tip, g.task.Name(), g.task.TaskId, resp.Result, resp.Message)
				return
			}
			stats.Fail++
			defaultLogf("%s: 任务[%s](%s) 第%d次被拒: Result=%d %s",
				tip, g.task.Name(), g.task.TaskId, i+1, resp.Result, resp.Message)
			return
		}
		names := resp.Data.RewardList.RewardNames()
		if names == "无" {
			// 该 TaskId 已经没有可领的奖励，后面的重复记录不用再试
			defaultLogf("%s: 任务[%s](%s) 第%d次提交无奖励，结束该任务",
				tip, g.task.Name(), g.task.TaskId, i+1)
			return
		}
		stats.Success++
		stats.addRewards(resp.Data.RewardList)
		defaultLogf("%s: ✔ 任务[%s](%s) 第%d次领到: %s",
			tip, g.task.Name(), g.task.TaskId, i+1, names)
	}
}

// Stats 统计一次运行的结果。
type Stats struct {
	Success  int
	Fail     int
	Skip     int
	Score    int // 本次领到的积分（从奖励名里解析）
	Fragment int // 本次领到的章节卡碎片
}

// addRewards 从奖励名里粗解析积分/章节卡数量，例如 "+5积分"、"20点章节卡"。
func (s *Stats) addRewards(list RewardList) {
	for _, name := range list.RewardNamesSlice() {
		n := leadingInt(name)
		if n == 0 {
			continue
		}
		switch {
		case strings.Contains(name, "积分"), strings.Contains(name, "点币"):
			s.Score += n
		case strings.Contains(name, "章节卡"), strings.Contains(name, "碎片"):
			s.Fragment += n
		}
	}
}

// leadingInt 取出字符串里第一段连续数字。
func leadingInt(s string) int {
	start, end := -1, -1
	for i, r := range s {
		if r >= '0' && r <= '9' {
			if start < 0 {
				start = i
			}
			end = i + 1
			continue
		}
		if start >= 0 {
			break
		}
	}
	if start < 0 {
		return 0
	}
	n, _ := strconv.Atoi(s[start:end])
	return n
}

// DoTask 执行勾选的任务。任何一个任务失败都不会中断其余任务。
func DoTask(api *QiDianApi, ttps ...TaskType) error {
	adv, err := api.AdvMainPage()
	if err != nil {
		return fmt.Errorf("拉取福利中心主页失败（凭据/签名可能已失效）: %w", err)
	}
	if !adv.IsSuccess() {
		return fmt.Errorf("福利中心主页返回失败: Result=%d Message=%s", adv.Result, adv.Message)
	}
	tip := api.TipName()
	defaultLogf("%s: 用户 %s，本周积分收益 %s", tip, adv.Data.NickName, adv.Data.UserRewardModule.ScoreCount)

	stats := &Stats{}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var errs []error

	// 更多任务(游戏心跳 10 分钟)单独开协程，wg.Add 必须在启动前
	if contains(ttps, TPMoreRewardTab) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := doMoreRewardTab(api, adv, stats); err != nil {
				mu.Lock()
				errs = append(errs, err)
				mu.Unlock()
			}
		}()
	}

	rest := make([]TaskType, 0, len(ttps))
	for _, t := range ttps {
		if t == TPMoreRewardTab {
			continue
		}
		rest = append(rest, t)
	}
	if err := doSimpleTasks(api, adv, stats, rest...); err != nil {
		errs = append(errs, err)
	}
	wg.Wait()

	defaultLogf("%s: 本次结果 成功领奖 %d 次 / 失败 %d / 跳过 %d，约 +%d 积分 / +%d 章节卡",
		tip, stats.Success, stats.Fail, stats.Skip, stats.Score, stats.Fragment)
	return errors.Join(errs...)
}

func contains(ttps []TaskType, t TaskType) bool {
	for _, x := range ttps {
		if x == t {
			return true
		}
	}
	return false
}

func doSimpleTasks(api *QiDianApi, adv *AdvMainPage, stats *Stats, ttps ...TaskType) error {
	if len(ttps) == 0 {
		return nil
	}
	all := collectTasks(adv, ttps...)
	groups := groupTasks(NotReceived(all))
	tip := api.TipName()
	defaultLogf("%s: 共 %d 条任务记录，去重后 %d 个 TaskId 待处理", tip, len(all), len(groups))
	if len(groups) == 0 {
		defaultLogf("%s: 没有可执行的任务（可能都已领取，或宝箱当前未开放）", tip)
		return nil
	}
	for _, g := range groups {
		need := requiredTimes(g.task)
		defaultLogf("%s: → 处理 [%s] TaskType=%d 需要%d次", tip, g.task.Name(), g.task.TaskType, need)
		runGroup(api, g, need, stats)
	}
	return nil
}

func doMoreRewardTab(api *QiDianApi, adv *AdvMainPage, stats *Stats) error {
	tip := api.TipName()
	list := NotReceived(adv.GetMoreRewardTabTaskList())
	if len(list) == 0 {
		defaultLogf("%s: 没有可做的更多任务", tip)
		return nil
	}
	// 先满足"玩游戏 10 分钟"的时长要求
	remain := needPlayGame(list, tip)
	if remain > 0 {
		if err := doPlayGame(api, tip, remain); err != nil {
			defaultLogf("%s: 游戏心跳中断: %v", tip, err)
		}
	}
	groups := groupTasks(list)
	for _, g := range groups {
		if IsUnsupportedTask(g.task.TaskType) {
			stats.Skip++
			defaultLogf("%s: 跳过[%s] TaskType=%d（需要跳外部App/充值，脚本做不了）",
				tip, g.task.Name(), g.task.TaskType)
			continue
		}
		runGroup(api, g, 1, stats)
	}
	return nil
}

// needPlayGame 返回还需要多少次心跳（每次 30s*2=60s 计一段）。
// Task.Total=10, Unit=1 表示需要 10 个"2 分钟"单位=20 次心跳。
func needPlayGame(taskList TaskList, nickName string) int {
	for _, task := range taskList {
		if task.TaskType == TPMoreRewardTabPlayGame {
			need := (task.Total - task.Process) * 2
			defaultLogf("%s: 游戏任务 已玩 %d/%d 段，还需 %d 次心跳(约 %d 分钟)",
				nickName, task.Process, task.Total, need, need*heartBeatTime/60)
			if need < 0 {
				return 0
			}
			return need
		}
	}
	return 0
}

func doPlayGame(api *QiDianApi, nickName string, heartBeatCount int) error {
	for i := 0; i < heartBeatCount; i++ {
		beat, err := api.UrlHeartBeat()
		if err != nil {
			return err
		}
		if beat != nil && beat.Code != 0 {
			defaultLogf("%s: 心跳返回异常 code=%d msg=%s", nickName, beat.Code, beat.Msg)
		}
		defaultLogf("%s: 正在玩游戏，累计 %d 秒", nickName, heartBeatTime*(i+1))
		time.Sleep(time.Second * heartBeatTime)
	}
	return nil
}
