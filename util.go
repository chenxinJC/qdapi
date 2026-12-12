package qdapi

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// GetProxyClient 若本机 8888 有抓包代理(Charles/Fiddler)则走代理，否则直连。
func GetProxyClient() *http.Client {
	address := "localhost:8888"
	conn, err := net.DialTimeout("tcp", address, time.Second*2)
	if err != nil {
		return GetInsecureClient()
	}
	conn.Close()
	proxyURL, err := url.Parse("http://" + address)
	if err != nil {
		log.Printf("代理地址无效: %v", err)
		return GetInsecureClient()
	}
	return &http.Client{
		Timeout: 25 * time.Second,
		Transport: &http.Transport{
			Proxy: http.ProxyURL(proxyURL),
			TLSClientConfig: &tls.Config{
				InsecureSkipVerify: true,
			},
		},
	}
}

func GetInsecureClient() *http.Client {
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	return &http.Client{
		Timeout:   25 * time.Second,
		Transport: tr,
	}
}

// LoadConfigFromJSON 读取多账号配置：容忍 BOM 与 // /* */ 注释（github action 里
// secret 注入后经常带注释），并对每个账号做基本校验。
func LoadConfigFromJSON(filename string) ([]QiDianApiConfig, error) {
	raw, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	raw = stripBOM(raw)
	raw = stripComments(raw)

	var config []QiDianApiConfig
	dec := json.NewDecoder(bytes.NewReader(raw))
	if err := dec.Decode(&config); err != nil {
		return nil, err
	}
	valid := make([]QiDianApiConfig, 0, len(config))
	for i, c := range config {
		if c.QdInfo == "" || c.SdkSign == "" {
			log.Printf("第 %d 个账号缺少 QDInfo/SDKSign，已跳过", i+1)
			continue
		}
		if c.YwKey == "" || c.YwGuid == "" {
			log.Printf("第 %d 个账号缺少 ywkey/ywguid，已跳过", i+1)
			continue
		}
		if len(c.TaskType) == 0 {
			c.TaskType = []TaskType{TPSurpriseBenefit, TPDailyBenefit, TPVideoRewardTabTaskList}
		}
		valid = append(valid, c)
	}
	if len(valid) == 0 {
		return nil, errNoValidConfig
	}
	return valid, nil
}

var errNoValidConfig = &configError{"config.json 里没有有效的账号配置（需要 QdInfo/SdkSign/YwKey/YwGuid）"}

type configError struct{ msg string }

func (e *configError) Error() string { return e.msg }

func SaveConfigToJSON(filename string, data interface{}) error {
	file, err := os.Create(filename)
	if err != nil {
		return err
	}
	defer file.Close()
	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	encoder.SetEscapeHTML(false)
	return encoder.Encode(data)
}

func stripBOM(b []byte) []byte {
	return bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
}

// stripComments 去掉 JSON 里的 // 与 /* */ 注释（字符串内的不动）。
func stripComments(b []byte) []byte {
	var out bytes.Buffer
	inStr := false
	esc := false
	for i := 0; i < len(b); i++ {
		c := b[i]
		if inStr {
			out.WriteByte(c)
			if esc {
				esc = false
			} else if c == '\\' {
				esc = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			out.WriteByte(c)
			continue
		}
		if c == '/' && i+1 < len(b) {
			if b[i+1] == '/' {
				for i < len(b) && b[i] != '\n' {
					i++
				}
				out.WriteByte('\n')
				continue
			}
			if b[i+1] == '*' {
				i += 2
				for i+1 < len(b) && !(b[i] == '*' && b[i+1] == '/') {
					i++
				}
				i++
				continue
			}
		}
		out.WriteByte(c)
	}
	return out.Bytes()
}

// Sanitize 脱敏打印凭据，避免把 cookie 写进公开日志。
func Sanitize(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= 8 {
		return "***"
	}
	return s[:4] + "***" + s[len(s)-4:]
}
