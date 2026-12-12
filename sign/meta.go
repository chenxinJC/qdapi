package sign

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Meta 持有一次抓包得到的 QDInfo / SDKSign 明文分段，负责在每次请求前
// 刷新时间戳、URL 哈希并重新加密。
//
// 关键点：一次请求的两段密文必须在同一把锁里、用同一个时间戳生成。
// 旧版本把 ModifyTimeStamp / QDInfo / SDKSign 拆成三次调用，多账号并发时
// 会互相覆盖，导致 SDKSign 里带的是另一个请求的时间戳或 URL 哈希，
// 服务端校验不过 → 表现为"脚本没反应/任务不生效"。
type Meta struct {
	QDInfoRaw  string
	SDKSignRaw string

	InfosRW MetaRW
	SdkRW   MetaRW

	mu sync.Mutex
}

func NewMeta(QDInfoRaw string, SDKSignRaw string) (*Meta, error) {
	m := &Meta{QDInfoRaw: QDInfoRaw, SDKSignRaw: SDKSignRaw}
	if err := m.parse(); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Meta) parse() error {
	qdInfo, err := DecryptQDInfo(m.QDInfoRaw)
	if err != nil {
		return fmt.Errorf("QDInfo 解密失败: %w", err)
	}
	// 不再截断：以抓包真实段数为准，App 升级加段也能原样回传
	m.InfosRW = MetaRW{data: strings.Split(qdInfo, "|"), dataStruct: QDInfoStruct}

	sdkSign, err := DecryptSDKSign(m.SDKSignRaw)
	if err != nil {
		return fmt.Errorf("SDKSign 解密失败: %w", err)
	}
	m.SdkRW = MetaRW{data: strings.Split(sdkSign, "|"), dataStruct: SDKSignStruct}

	if m.InfosRW.Len() < 2 {
		return fmt.Errorf("输入的 QDInfo 有问题（解密后只有 %d 段）", m.InfosRW.Len())
	}
	if m.SdkRW.Len() < 2 {
		return fmt.Errorf("输入的 SDKSign 有问题（解密后只有 %d 段）", m.SdkRW.Len())
	}
	return nil
}

func (m *Meta) String() string {
	sb := strings.Builder{}
	sb.WriteString(fmt.Sprintf("QDInfo(%d段):\n", m.InfosRW.Len()))
	names := m.InfosRW.Snames()
	for i, v := range m.InfosRW.data {
		name := "未知段"
		if i < len(names) {
			name = names[i]
		}
		sb.WriteString(fmt.Sprintf("  [%02d]%s=%s\n", i, name, v))
	}
	sb.WriteString(fmt.Sprintf("SDKSign(%d段):\n", m.SdkRW.Len()))
	names = m.SdkRW.Snames()
	for i, v := range m.SdkRW.data {
		name := "未知段"
		if i < len(names) {
			name = names[i]
		}
		sb.WriteString(fmt.Sprintf("  [%02d]%s=%s\n", i, name, v))
	}
	return sb.String()
}

// Sign 原子地生成一次请求所需的 QDInfo 与 SDKSign。
// 两个密文共用同一个毫秒时间戳，且 SDKSign 的 Hash(URL) 按本次 uri 计算。
func (m *Meta) Sign(uri string) (qdInfo, sdkSign string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	// 时间戳段在老抓包里可能不存在（段数不足），忽略这类错误即可
	_ = m.InfosRW.Modify(FiledTimestamp, ts)
	_ = m.SdkRW.Modify(FiledTimestamp, ts)
	_ = m.SdkRW.Modify(FiledHashUrl, hash(normParams(uri)))

	qdInfo, err = EncryptQDInfo(strings.Join(m.InfosRW.data, "|"))
	if err != nil {
		return "", "", err
	}
	sdkSign, err = EncryptSDKSign(strings.Join(m.SdkRW.data, "|"))
	if err != nil {
		return "", "", err
	}
	return qdInfo, sdkSign, nil
}

// ---- 兼容旧调用方式（单个调用之间不再保证原子性，仅供调试/工具使用）----

func (m *Meta) ModifyTimeStamp() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	_ = m.InfosRW.Modify(FiledTimestamp, ts)
	_ = m.SdkRW.Modify(FiledTimestamp, ts)
	return nil
}

func (m *Meta) QDInfo() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return EncryptQDInfo(strings.Join(m.InfosRW.data, "|"))
}

func (m *Meta) SDKSign(uri string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_ = m.SdkRW.Modify(FiledHashUrl, hash(normParams(uri)))
	return EncryptSDKSign(strings.Join(m.SdkRW.data, "|"))
}

// Set 修改段值（工具/排查用）。
func (m *Meta) Set(name, val string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.InfosRW.Modify(name, val); err != nil {
		return err
	}
	return m.SdkRW.Modify(name, val)
}

// UserAgent 按 cookie 里的机型/版本动态拼，避免版本号写死后被判定为旧客户端。
func (m *Meta) UserAgent() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	ver := m.InfosRW.Sget(FiledAppversion)
	code := m.InfosRW.Sget("系统版本Code")
	android := m.InfosRW.Sget("系统安卓版本号")
	device := m.InfosRW.Sget(FiledSystem)
	source := m.InfosRW.Sget("source2")

	if ver == "" {
		ver = "7.9.486"
	}
	if code == "" {
		code = "1656"
	}
	if android == "" {
		android = "13"
	}
	if device == "" {
		device = "2106118C"
	}
	if source == "" {
		source = "1002140"
	}
	return fmt.Sprintf("Mozilla/5.0 (Linux; Android %s; %s Build/UKQ1.231207.002; wv) "+
		"AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/129.0.6668.100 Mobile Safari/537.36 "+
		"QDJSSDK/1.0  QDNightStyle_1  QDReaderAndroid/%s/%s/%s/Xiaomi/QDShowNativeLoading",
		android, device, ver, code, source)
}

// AppVersion 当前 cookie 声明的客户端版本。
func (m *Meta) AppVersion() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.InfosRW.Sget(FiledAppversion)
}

// Token 当前 cookie 里的用户 token（用于日志脱敏判断）。
func (m *Meta) Token() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.SdkRW.Sget("未知字符串")
}

// normParams 计算 SDKSign 需要的 Hash(URL)：只取 query，小写 key 排序后 md5。
func normParams(urlStr string) string {
	idx := strings.Index(urlStr, "?")
	if idx == -1 {
		return ""
	}
	queryParts := urlStr[idx+1:]
	if queryParts == "" {
		return ""
	}
	parts := strings.Split(queryParts, "&")
	queries := make([]string, 0, len(parts))
	for _, part := range parts {
		pos := strings.Index(part, "=")
		if pos == -1 {
			queries = append(queries, strings.ToLower(part)+"=")
		} else {
			key := strings.ToLower(part[:pos])
			value := url.QueryEscape(part[pos+1:])
			queries = append(queries, key+"="+value)
		}
	}
	sort.Strings(queries)
	return strings.Join(queries, "&")
}

// HashURLParams 暴露 query 规范化结果，供体检工具比对。
func HashURLParams(urlStr string) string { return hash(normParams(urlStr)) }

func hash(input string) string {
	h := md5.New()
	h.Write([]byte(input))
	return hex.EncodeToString(h.Sum(nil))
}
