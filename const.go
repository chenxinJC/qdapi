package qdapi

import "strconv"

const UrlArgus = "https://h5.if.qidian.com/argus/api/"
const UrlArgusV1 = UrlArgus + "v1/"
const UrlArgusV2 = UrlArgus + "v2/"
const UrlCheckIn = UrlArgusV2 + "checkin/checkin"
const UrlCheckInDetail = UrlArgusV2 + "checkin/detail"
const UrlAdvMainPage = UrlArgusV2 + "video/adv/mainPage"
const UrlFinishWatch = UrlArgusV1 + "video/adv/finishWatch"
const UrlReceiveTaskReward = UrlArgusV1 + "video/adv/receiveTaskReward"
const UrlHeartBeat = "https://lygame.qidian.com/home/log/heartbeat?gameId=201743&platformId=1"

const (
	//一小时一个的宝箱
	TPSurpriseBenefit TaskType = iota + 1
	//每天的8个任务(广告任务, 同一个TaskId, 只提交一次)
	TPDailyBenefit
	//看3个得10点的任务
	TPVideoRewardTabTaskList
	//更多任务 游戏+30点 等等  暂不支持
	TPMoreRewardTab
	//阅读页广告任务(TaskType=300), 新模块
	TPReadingPageTaskList
)

const (
	//104=前往游戏中心玩游戏10分钟奖励10点币
	//103=前往游戏中心任意一款游戏充值1次奖励30点币
	//121=签到互动多重福利(微博)/登陆携程领积分当钱花
	//222=打开推送通知，次日（24h）后可领取奖励
	//223=新打开推送通知累计36/64天
	TPMoreRewardTabPlayGame   = 104
	TPMoreRewardTabMoneyGame  = 103
	TPMoreRewardTabOtherApp   = 121
	TPMoreRewardTabNotify     = 222
	TPMoreRewardTabNotifyDays = 223
	//250/260=签到/浏览领100积分类, 需要外部App跳转
	TPMoreRewardTabScore250 = 250
	TPMoreRewardTabScore260 = 260
	//300=阅读页广告任务
	TPReadingPageTask = 300
)

// 这些任务需要跳外部App/真实充值/推送授权, 脚本无法完成, 提交只会浪费请求
var NotSupportTaskType = []int{
	TPMoreRewardTabMoneyGame,
	TPMoreRewardTabOtherApp,
	TPMoreRewardTabNotify,
	TPMoreRewardTabNotifyDays,
	TPMoreRewardTabScore250,
	TPMoreRewardTabScore260,
	// 阅读页广告任务(300)：服务端校验真实阅读页广告曝光，
	// 脚本提交一律返回 Result=-10003，刷不出来。
	TPReadingPageTask,
}

type QiDianApiConfig struct {
	QdInfo   string `json:"QdInfo"`
	SdkSign  string `json:"SdkSign"`
	YwKey    string `json:"YwKey"`
	YwGuid   string `json:"YwGuid"`
	TaskType []TaskType
}

// RiskConf 是签到接口的风控挑战。它一旦出现，说明这次签到没有生效，
// 需要在 App 里人工过一次极验验证码，脚本拿不到。
type RiskConf struct {
	BanId       int    `json:"BanId"`
	BanMessage  string `json:"BanMessage"`
	CaptchaAId  string `json:"CaptchaAId"`
	CaptchaType int    `json:"CaptchaType"`
	CaptchaURL  string `json:"CaptchaURL"`
	Challenge   string `json:"Challenge"`
	Gt          string `json:"Gt"`
	NewCaptcha  int    `json:"NewCaptcha"`
	Offline     int    `json:"Offline"`
	PhoneNumber string `json:"PhoneNumber"`
	SessionKey  string `json:"SessionKey"`
}

func (r *RiskConf) Triggered() bool {
	return r != nil && (r.BanId != 0 || r.CaptchaType != 0 || r.Gt != "")
}

type BaseResp struct {
	Data    interface{} `json:"Data"`
	Message string      `json:"Message"`
	Result  int         `json:"Result"`
}

func (r *BaseResp) IsSuccess() bool {
	return r.Result == 0
}

type HeartBeatResp struct {
	Code  int           `json:"code"`
	Msg   string        `json:"msg"`
	Data  interface{}   `json:"data"`
	Extra []interface{} `json:"extra"`
}

type CheckinResp struct {
	BaseResp
	Data struct {
		CurrentReadingTime int   `json:"CurrentReadingTime"`
		BookId             int   `json:"BookId"`
		CanRecheckIn       int   `json:"CanRecheckIn"`
		CardType           int   `json:"CardType"`
		ChapterId          int   `json:"ChapterId"`
		Date               int64 `json:"Date"`
		FragId             int   `json:"FragId"`
		HasCheckIn         int   `json:"HasCheckIn"`
		HasVideoCheckin    int   `json:"HasVideoCheckin"`
		IsToday            int   `json:"IsToday"`
		NoBrokenTime       int   `json:"NoBrokenTime"`
		Rewards            []struct {
			Count            int    `json:"Count"`
			HasVideoUrge     int    `json:"HasVideoUrge"`
			LotteryCount     int    `json:"LotteryCount"`
			RewardId         int    `json:"RewardId"`
			RewardImage      string `json:"RewardImage"`
			RewardName       string `json:"RewardName"`
			RewardSimpleName string `json:"RewardSimpleName"`
			StrategyId       int    `json:"StrategyId"`
			Type             int    `json:"Type"`
		} `json:"Rewards"`
		ShareStatus        int       `json:"ShareStatus"`
		ShowAd             int       `json:"ShowAd"`
		TwiceRewardText    string    `json:"TwiceRewardText"`
		TwiceRewardTextEnd string    `json:"TwiceRewardTextEnd"`
		UserNickName       string    `json:"UserNickName"`
		VideoButtonTag     string    `json:"VideoButtonTag"`
		RiskConf           *RiskConf `json:"RiskConf"`
	} `json:"Data"`
}

func (c *CheckinResp) GetNickName() string {
	if !c.IsSuccess() {
		return c.Message
	}
	return c.Data.UserNickName
}
func (c *CheckinResp) GetTimeStamp() string {
	if !c.IsSuccess() {
		return c.Message
	}
	return strconv.FormatInt(c.Data.Date, 10)
}
func (c *CheckinResp) Risk() *RiskConf {
	return c.Data.RiskConf
}

// CheckinDetail 是签到状态明细, 用来判断"今天到底签没签成"。
type CheckinDetail struct {
	BaseResp
	Data struct {
		AdvEnable                int    `json:"AdvEnable"`
		Balance                  int    `json:"Balance"`
		BasicStrategyId          int    `json:"BasicStrategyId"`
		ChapterFragmentBalance   int    `json:"ChapterFragmentBalance"`
		CheckInDescUrl           string `json:"CheckInDescUrl"`
		CheckInInfoOfCurrentWeek []struct {
			CheckInDate         int   `json:"CheckInDate"`
			CheckInStatus       int   `json:"CheckInStatus"`
			CheckInTime         int64 `json:"CheckInTime"`
			IsChallengeFinished int   `json:"IsChallengeFinished"`
			IsConvertDay        int   `json:"IsConvertDay"`
			Rewards             []struct {
				Count            int    `json:"Count"`
				HasVideoUrge     int    `json:"HasVideoUrge"`
				LotteryCount     int    `json:"LotteryCount"`
				RewardImage      string `json:"RewardImage"`
				RewardName       string `json:"RewardName"`
				RewardShowText   string `json:"RewardShowText"`
				RewardSimpleName string `json:"RewardSimpleName"`
				StrategyId       int    `json:"StrategyId"`
				Type             int    `json:"Type"`
			} `json:"Rewards"`
			ShowType int `json:"ShowType"`
		} `json:"CheckInInfoOfCurrentWeek"`
		TodayCheckInStatus int `json:"TodayCheckInStatus"`
	} `json:"Data"`
}

type AdvMainPage struct {
	BaseResp
	Data struct {
		Avatar      string `json:"Avatar"`
		BaizeModule struct {
			BubbleText      []interface{} `json:"BubbleText"`
			DecorateId      int           `json:"DecorateId"`
			DecorateTimeout string        `json:"DecorateTimeout"`
			DecrateStauts   int           `json:"DecrateStauts"`
			Energy          int           `json:"Energy"`
		} `json:"BaizeModule"`
		DailyBenefitModule struct {
			Count          int      `json:"Count"`
			Desc           string   `json:"Desc"`
			NormalTaskType int      `json:"NormalTaskType"`
			Process        int      `json:"Process"`
			RotateText     []string `json:"RotateText"`
			TaskList       TaskList `json:"TaskList"`
			Title          string   `json:"Title"`
		} `json:"DailyBenefitModule"`
		EncryptedGuid   string `json:"EncryptedGuid"`
		Guid            string `json:"Guid"`
		IndexBannerTabs []struct {
			BannerDesc   string `json:"BannerDesc"`
			BannerId     string `json:"BannerId"`
			BusinessType int    `json:"BusinessType"`
			ButtonDesc   string `json:"ButtonDesc"`
			LinkUrl      string `json:"LinkUrl"`
			TaskType     string `json:"TaskType"`
		} `json:"IndexBannerTabs"`
		LastRewardItems []struct {
			LinkUrl   string `json:"LinkUrl"`
			TabDesc   string `json:"TabDesc"`
			TabImgUrl string `json:"TabImgUrl"`
			TabName   string `json:"TabName"`
		} `json:"LastRewardItems"`
		MoreRewardTab struct {
			CurrentTime int64    `json:"CurrentTime"`
			ExpireTime  int64    `json:"ExpireTime"`
			TaskList    TaskList `json:"TaskList"`
			Title       string   `json:"Title"`
		} `json:"MoreRewardTab"`
		// 阅读页广告任务(新), TaskType=300
		ReadingPageTaskModule struct {
			TaskId   string `json:"TaskId"`
			RuleUrl  string `json:"RuleUrl"`
			TaskList []struct {
				TaskId      string `json:"TaskId"`
				TaskRawId   string `json:"TaskRawId"`
				TaskType    int    `json:"TaskType"`
				Title       string `json:"Title"`
				SubTaskId   string `json:"SubTaskId"`
				IsFinished  int    `json:"IsFinished"`
				IsReceived  int    `json:"IsReceived"`
				Process     int    `json:"Process"`
				Total       int    `json:"Total"`
				RewardDesc  string `json:"RewardDesc"`
				RewardImg   string `json:"RewardImg"`
				DisplaySort int    `json:"DisplaySort"`
			} `json:"TaskList"`
		} `json:"ReadingPageTaskModule"`
		NickName string `json:"NickName"`
		// 宝箱任务: 接口空闲时整个字段为 null
		SurpriseBenefit  *SurpriseBenefit `json:"SurpriseBenefit"`
		UserRewardModule struct {
			RewardCount string `json:"RewardCount"`
			RewardTitle string `json:"RewardTitle"`
			ScoreCount  string `json:"ScoreCount"`
			ScoreTitle  string `json:"ScoreTitle"`
		} `json:"UserRewardModule"`
		VideoRewardTab struct {
			CurrentTime int64    `json:"CurrentTime"`
			ExpireTime  int64    `json:"ExpireTime"`
			TaskList    TaskList `json:"TaskList"`
			Title       string   `json:"Title"`
		} `json:"VideoRewardTab"`
	} `json:"Data"`
}

type SurpriseBenefit struct {
	Desc         string `json:"Desc"`
	IntervalTime string `json:"IntervalTime"`
	IsFinished   int    `json:"IsFinished"`
	TaskId       string `json:"TaskId"`
	TaskRawId    string `json:"TaskRawId"`
	Title        string `json:"Title"`
}

type TaskList []Task
type Task struct {
	CompleteTime  int    `json:"CompleteTime"`
	Desc          string `json:"Desc"`
	Title         string `json:"Title"`
	BubbleText    string `json:"BubbleText"`
	DisplaySort   int    `json:"DisplaySort"`
	Icon          string `json:"Icon"`
	IsFinished    int    `json:"IsFinished"`
	IsReceived    int    `json:"IsReceived"`
	MileStoneType int    `json:"MileStoneType"`
	Process       int    `json:"Process"`
	RewardDesc    string `json:"RewardDesc,omitempty"`
	TaskId        string `json:"TaskId"`
	TaskRawId     string `json:"TaskRawId"`
	TaskType      int    `json:"TaskType"`
	Total         int    `json:"Total"`
	Unit          int    `json:"Unit"`
}

// Name 返回可读的任务名, 优先 Title 再退到 Desc。
func (t Task) Name() string {
	if t.Title != "" {
		return t.Title
	}
	return t.Desc
}

func (adv *AdvMainPage) GetSurpriseBenefit() *SurpriseBenefit {
	return adv.Data.SurpriseBenefit
}
func (adv *AdvMainPage) GetDailyBenefitTaskList() TaskList {
	return adv.Data.DailyBenefitModule.TaskList
}
func (adv *AdvMainPage) GetMoreRewardTabTaskList() TaskList {
	return adv.Data.MoreRewardTab.TaskList
}

// 只有第一个是10点
func (adv *AdvMainPage) GetVideoRewardTabTaskList(onlyFirst bool) TaskList {
	list := adv.Data.VideoRewardTab.TaskList
	if len(list) == 0 {
		return nil
	}
	if onlyFirst {
		return list[:1]
	}
	return list
}

// GetReadingPageTaskList 阅读页广告任务(TaskType=300)。
func (adv *AdvMainPage) GetReadingPageTaskList() TaskList {
	out := make(TaskList, 0, len(adv.Data.ReadingPageTaskModule.TaskList))
	for _, t := range adv.Data.ReadingPageTaskModule.TaskList {
		out = append(out, Task{
			TaskId:      t.TaskId,
			TaskRawId:   t.TaskRawId,
			TaskType:    t.TaskType,
			Title:       t.Title,
			Desc:        t.RewardDesc,
			IsFinished:  t.IsFinished,
			IsReceived:  t.IsReceived,
			Process:     t.Process,
			Total:       t.Total,
			DisplaySort: t.DisplaySort,
		})
	}
	return out
}

type FinishWatch struct {
	BaseResp
	Data struct {
		RewardList RewardList `json:"RewardList"`
	}
}
type RewardList []struct {
	Desc string `json:"Desc"`
	Icon string `json:"Icon"`
}

// RewardNames 把奖励列表拍平成可打印文本。
func (r RewardList) RewardNames() string {
	if len(r) == 0 {
		return "无"
	}
	sb := ""
	for i, it := range r {
		if i > 0 {
			sb += "、"
		}
		sb += it.Desc
	}
	return sb
}

// RewardNamesSlice 返回奖励描述列表，供统计使用。
func (r RewardList) RewardNamesSlice() []string {
	out := make([]string, 0, len(r))
	for _, it := range r {
		if it.Desc != "" {
			out = append(out, it.Desc)
		}
	}
	return out
}
