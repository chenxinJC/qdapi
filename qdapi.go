package qdapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/pzx521521/qdapi/sign"
)

// Request 发一次请求并把 Data 解到 T。返回值是 *T，方便直接判空。
func Request[T any](qd *QiDianApi, uri string, method string, data interface{}) (*T, error) {
	body, err := qd.request(uri, method, data)
	if err != nil {
		return nil, err
	}
	var ret *T
	if err := json.Unmarshal(body, &ret); err != nil {
		return nil, errors.Join(err, errors.New(truncate(string(body), 300)))
	}
	if ret == nil {
		return nil, fmt.Errorf("响应为空: %s", truncate(string(body), 300))
	}
	return ret, nil
}

type QiDianApi struct {
	meta     *sign.Meta
	Cli      *http.Client
	ywkey    string
	ywguid   string
	NickName string

	// LegacyQuery=true 时表单数据拼到 URL query（旧行为）；
	// 默认 true：实测只有 query 形态能通过服务端签名校验（body 形态缺风控字段集会返回 -3 签名错误）。
	LegacyQuery bool
	// MaxRetry 网络/5xx 重试次数，默认 2。
	MaxRetry int
	// Logf 可注入日志函数，默认 log.Printf。
	Logf func(format string, args ...any)
}

func NewQiDianApi(meta *sign.Meta, ywkey, ywguid string) *QiDianApi {
	return &QiDianApi{
		meta:        meta,
		Cli:         &http.Client{Timeout: 25 * time.Second},
		ywkey:       ywkey,
		ywguid:      ywguid,
		MaxRetry:    2,
		LegacyQuery: true,
	}
}

// Meta 暴露签名上下文（体检工具用）。
func (qd *QiDianApi) Meta() *sign.Meta { return qd.meta }

func (qd *QiDianApi) TipName() string {
	return qd.meta.AppVersion() + "|" + qd.ywguid + "|" + qd.NickName
}

func (qd *QiDianApi) logf(format string, args ...any) {
	if qd.Logf != nil {
		qd.Logf(format, args...)
		return
	}
	defaultLogf(format, args...)
}

// CheckIn 签到。注意：返回 Result=0 不代表签到成功，
// 服务端会塞 Data.RiskConf（极验验证码）表示这次被风控拦下。
func (qd *QiDianApi) CheckIn() (*CheckinResp, error) {
	return Request[CheckinResp](qd, UrlCheckIn, http.MethodPost, nil)
}

// CheckInDetail 签到状态明细：本周签到进度、余额、今日是否已签。
func (qd *QiDianApi) CheckInDetail() (*CheckinDetail, error) {
	return Request[CheckinDetail](qd, UrlCheckInDetail, http.MethodGet, nil)
}

func (qd *QiDianApi) AdvMainPage() (*AdvMainPage, error) {
	req, err := Request[AdvMainPage](qd, UrlAdvMainPage, http.MethodGet, nil)
	if err != nil {
		return nil, err
	}
	if req.Data.NickName != "" {
		qd.NickName = req.Data.NickName
	}
	return req, nil
}

// FinishWatch 上报"看了一个广告/视频"，服务端据此发奖。
func (qd *QiDianApi) FinishWatch(Id string) (*FinishWatch, error) {
	data := "taskId=" + Id + "&BanId=0&BanMessage=&CaptchaAId=&CaptchaType=0&CaptchaURL=&Challenge=&Gt=&NewCaptcha=0&Offline=0&PhoneNumber=&SessionKey="
	return Request[FinishWatch](qd, UrlFinishWatch, http.MethodPost, data)
}

// ReceiveTaskReward 领取任务奖励（游戏/推送到账类任务用）。
func (qd *QiDianApi) ReceiveTaskReward(Id string) (*FinishWatch, error) {
	data := "taskId=" + Id
	return Request[FinishWatch](qd, UrlReceiveTaskReward, http.MethodPost, data)
}

// UrlHeartBeat 游戏中心心跳，每 30s 一次，累计满足游戏时长任务。
func (qd *QiDianApi) UrlHeartBeat() (*HeartBeatResp, error) {
	return Request[HeartBeatResp](qd, UrlHeartBeat, http.MethodGet, nil)
}

// Ping 连通性探测：拉一次主页面，判断签名/凭据是否还有效。
func (qd *QiDianApi) Ping() error {
	adv, err := qd.AdvMainPage()
	if err != nil {
		return err
	}
	if !adv.IsSuccess() {
		return fmt.Errorf("接口返回 Result=%d Message=%q", adv.Result, adv.Message)
	}
	return nil
}

func (qd *QiDianApi) header(req *http.Request, sdkSign string) {
	req.Header.Set("SDKSign", sdkSign)
	req.Header.Set("User-Agent", qd.meta.UserAgent())
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
}

// Do 用当前签名上下文发送任意请求，返回原始响应体。
// 调试新接口（抓包对比）时直接用，不必往库里加专用方法。
func (qd *QiDianApi) Do(uri, method string, data any) ([]byte, error) {
	return qd.request(uri, method, data)
}

// formBody 标记"这是表单字符串"，区别于 JSON 对象。
type formBody string

func (qd *QiDianApi) request(uri string, method string, data any) ([]byte, error) {
	var payload []byte
	var contentType string
	reqURL := uri

	switch v := data.(type) {
	case nil:
	case string:
		if qd.LegacyQuery {
			reqURL = uri + "?" + v
		} else {
			payload = []byte(v)
			contentType = "application/x-www-form-urlencoded"
		}
	case formBody:
		if qd.LegacyQuery {
			reqURL = uri + "?" + string(v)
		} else {
			payload = []byte(v)
			contentType = "application/x-www-form-urlencoded"
		}
	default:
		b, err := json.Marshal(data)
		if err != nil {
			return nil, err
		}
		payload = b
		contentType = "application/json"
	}

	var lastErr error
	retries := qd.MaxRetry
	if retries < 0 {
		retries = 0
	}
	for attempt := 0; attempt <= retries; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(attempt) * 800 * time.Millisecond)
		}
		qdInfo, sdkSign, err := qd.meta.Sign(reqURL)
		if err != nil {
			return nil, err
		}
		var body io.Reader
		if len(payload) > 0 {
			body = bytes.NewReader(payload)
		}
		req, err := http.NewRequest(method, reqURL, body)
		if err != nil {
			return nil, err
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		req.Header.Set("Cookie", NewCookies(qd.ywkey, qd.ywguid, qdInfo).String())
		qd.header(req, sdkSign)

		cli := qd.Cli
		if cli == nil {
			cli = http.DefaultClient
		}
		resp, err := cli.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		respData, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(respData), 200))
			continue
		}
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(string(respData), 300))
		}
		return respData, nil
	}
	return nil, fmt.Errorf("请求失败(已重试%d次): %w", retries, lastErr)
}

func truncate(s string, n int) string {
	s = strings.ReplaceAll(strings.TrimSpace(s), "\n", " ")
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
