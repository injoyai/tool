package timer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/injoyai/conv/cfg"
)

var (
	maxKey   = regexp.MustCompile(`^scx-([1-9][0-9]{0,19})-[A-Za-z0-9]{24}$`)
	sc3Key   = regexp.MustCompile(`^sctp([0-9]+)t[A-Za-z0-9_-]+$`)
	turboKey = regexp.MustCompile(`^SCT[A-Za-z0-9_-]+$`)

	serverChanClient = &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
)

func serverChan(title, msg string) error {
	key := strings.TrimSpace(os.Getenv("SERVERCHAN_SENDKEY"))
	if key == "" {
		key = strings.TrimSpace(cfg.GetString("notice.serverchan.key"))
	}
	if key == "" {
		return errors.New("请配置 SERVERCHAN_SENDKEY 或 notice.serverchan.key")
	}

	req, err := serverChanRequest(key, title, msg)
	if err != nil {
		return err
	}
	resp, err := serverChanClient.Do(req)
	if err != nil {
		// 旧接口的 URL 含有完整密钥，不能将网络错误原文写入任务日志。
		return errors.New("Server酱请求失败，请检查网络")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		if seconds, err := strconv.ParseUint(resp.Header.Get("Retry-After"), 10, 32); err == nil {
			return fmt.Errorf("Server酱限流 (HTTP 429)，请在 %d 秒后重试", seconds)
		}
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Server酱推送失败 (HTTP %d)", resp.StatusCode)
	}

	var result struct {
		MessageID string `json:"message_id"`
		Code      *int   `json:"code"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<10)).Decode(&result); err != nil {
		return errors.New("无法解析 Server酱响应")
	}
	if strings.HasPrefix(key, "scx-") {
		if strings.TrimSpace(result.MessageID) == "" {
			return errors.New("Server酱 Max 响应缺少 message_id")
		}
	} else if result.Code == nil || *result.Code != 0 {
		return errors.New("Server酱未受理推送，请检查 SendKey 和额度")
	}
	return nil
}

func serverChanRequest(key, title, msg string) (*http.Request, error) {
	if match := maxKey.FindStringSubmatch(key); match != nil {
		if strings.TrimSpace(title) == "" {
			return nil, errors.New("Server酱 Max 标题不能为空")
		}
		if len(msg) > 32<<10 {
			return nil, errors.New("Server酱 Max 正文超过 32 KB")
		}
		payload, err := json.Marshal(map[string]string{"title": title, "desp": msg})
		if err != nil {
			return nil, err
		}
		endpoint := "https://" + match[1] + ".max.ft07.com/v1/send"
		req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
		return req, nil
	}

	// 旧 Key 仍走原有表单接口，已开启旧 Key 接管的账号也使用此路径。
	var endpoint string
	if match := sc3Key.FindStringSubmatch(key); match != nil {
		endpoint = "https://" + match[1] + ".push.ft07.com/send/" + key + ".send"
	} else if turboKey.MatchString(key) {
		endpoint = "https://sctapi.ftqq.com/" + key + ".send"
	} else {
		return nil, errors.New("Server酱 SendKey 格式错误")
	}
	form := url.Values{"text": {title}, "desp": {msg}}
	req, err := http.NewRequest(http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req, nil
}
