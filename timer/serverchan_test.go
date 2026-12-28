package timer

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

const testMaxKey = "scx-123-AbCdEfGhIjKlMnOpQrStUv12"

type chanTransport func(*http.Request) (*http.Response, error)

func (f chanTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func mockServerChan(t *testing.T, transport chanTransport) {
	t.Helper()
	old := serverChanClient.Transport
	serverChanClient.Transport = transport
	t.Cleanup(func() { serverChanClient.Transport = old })
}

func TestServerChanMax(t *testing.T) {
	t.Setenv("SERVERCHAN_SENDKEY", " "+testMaxKey+"\n")
	calls := 0
	mockServerChan(t, func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.URL.String() != "https://123.max.ft07.com/v1/send" {
			t.Error("推送地址或方法错误")
		}
		if r.Header.Get("Authorization") != "Bearer "+testMaxKey || r.Header.Get("Content-Type") != "application/json" {
			t.Error("请求头错误")
		}
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body) != 2 || body["title"] != "备份" || body["desp"] != "**完成**\nA&B" {
			t.Error("通知内容错误")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"pushid":"401","message_id":"401"}`))}, nil
	})
	if err := serverChan("备份", "**完成**\nA&B"); err != nil || calls != 1 {
		t.Fatalf("请求次数 %d，错误 %v", calls, err)
	}
}

func TestServerChanLegacy(t *testing.T) {
	for key, endpoint := range map[string]string{
		"sctp456tOldKey": "https://456.push.ft07.com/send/sctp456tOldKey.send",
		"SCT456TOldKey":  "https://sctapi.ftqq.com/SCT456TOldKey.send",
	} {
		t.Setenv("SERVERCHAN_SENDKEY", key)
		mockServerChan(t, func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != endpoint || r.Header.Get("Authorization") != "" || r.PostFormValue("text") != "标题" || r.PostFormValue("desp") != "正文&" {
				t.Error("旧版请求不匹配")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"code":0}`))}, nil
		})
		if err := serverChan("标题", "正文&"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestServerChanForwardsMaxPayload(t *testing.T) {
	key := "scx-123-short_token"
	t.Setenv("SERVERCHAN_SENDKEY", key)
	msg := strings.Repeat("字", 11000)
	mockServerChan(t, func(r *http.Request) (*http.Response, error) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["title"] != "" || body["desp"] != msg || r.Header.Get("Authorization") != "Bearer "+key {
			t.Error("请求内容未原样传递")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Repeat(" ", 17000) + `{"message_id":"1"}`))}, nil
	})
	if err := serverChan("", msg); err != nil {
		t.Fatal(err)
	}
}

func TestServerChanInvalidInput(t *testing.T) {
	for _, key := range []string{"scx-abc-invalid", "sctp-bad"} {
		if _, err := serverChanRequest(key, "标题", ""); err == nil || strings.Contains(err.Error(), key) {
			t.Error("无法提取 UID 时应返回错误且不暴露密钥")
		}
	}
}

func TestServerChanErrors(t *testing.T) {
	for _, tc := range []struct {
		key        string
		status     int
		body, want string
	}{
		{testMaxKey, 200, `{"code":0}`, "message_id"},
		{testMaxKey, 200, "bad", "解析"},
		{testMaxKey, 401, testMaxKey, "401"},
		{testMaxKey, 429, "", "17 秒"},
		{"sctp456tOldKey", 200, `{"code":1}`, "未受理"},
		{"SCT456TOldKey", 0, "", "connection reset"},
		{testMaxKey, 0, "", "connection reset"},
	} {
		t.Setenv("SERVERCHAN_SENDKEY", tc.key)
		mockServerChan(t, func(r *http.Request) (*http.Response, error) {
			if tc.status == 0 {
				return nil, errors.New("connection reset " + r.URL.String() + tc.key)
			}
			return &http.Response{StatusCode: tc.status, Header: http.Header{"Retry-After": {"17"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		err := serverChan("标题", "")
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), tc.key) {
			t.Errorf("未安全返回预期错误 %q", tc.want)
		}
	}
}
