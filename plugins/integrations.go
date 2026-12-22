package plugins

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/momochong0/wmcms/models"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// 仅允许后台主动提交数据。配置与页面属性分离，避免将接口凭据带到前台。
type Integrations struct {
	SyncURL                                      string
	ApplyPrice                                   func(context.Context, *sql.Tx, int64, string, string) error
	AIURL, AIKey, Model, ERPURL, ERPKey, ChatURL string
	Transport                                    http.RoundTripper
}

func (s *Integrations) post(ctx context.Context, endpoint, key string, body any, result any) error {
	u, e := url.Parse(endpoint)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return errors.New("请配置有效的 HTTPS 接口地址")
	}
	data, e := json.Marshal(body)
	if e != nil {
		return e
	}
	req, e := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(data))
	if e != nil {
		return errors.New("请检查接口配置")
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	client := http.Client{Timeout: 20 * time.Second, Transport: s.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, e := client.Do(req)
	if e != nil {
		return errors.New("连接外部系统失败，请检查网络与配置")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("外部系统返回状态码 %d", resp.StatusCode)
	}
	if result != nil {
		if e = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(result); e != nil {
			return errors.New("外部系统响应格式不正确")
		}
	}
	return nil
}
func (s *Integrations) Draft(ctx context.Context, source, lang, mode string) (string, error) {
	if len(source) > 30000 || strings.TrimSpace(source) == "" || len(lang) > 60 || strings.TrimSpace(lang) == "" || s.Model == "" {
		return "", errors.New("请检查目标语言、模型和原文，原文最多 30000 字节")
	}
	instruction := "忠实翻译以下产品内容，保留型号、数字和单位，只输出译文"
	if mode == "seo" {
		instruction = "根据产品内容起草页面标题、摘要和关键词，不虚构认证或性能"
	}
	request := map[string]any{"model": s.Model, "messages": []map[string]string{{"role": "system", "content": instruction + "。目标语言：" + lang}, {"role": "user", "content": source}}}
	var result struct {
		Choices []struct{ Message struct{ Content string } }
	}
	if e := s.post(ctx, s.AIURL, s.AIKey, request, &result); e != nil {
		return "", e
	}
	if len(result.Choices) == 0 || strings.TrimSpace(result.Choices[0].Message.Content) == "" {
		return "", errors.New("接口未返回草稿")
	}
	return result.Choices[0].Message.Content, nil
}
func (s *Integrations) Send(ctx context.Context, i models.Inquiry, target string) error {
	if target == "chat" {
		var result struct{ ErrCode *int }
		if e := s.post(ctx, s.ChatURL, "", map[string]any{"msgtype": "text", "text": map[string]string{"content": fmt.Sprintf("询盘 #%d 待跟进，请登录后台查看。", i.ID)}}, &result); e != nil {
			return e
		}
		if result.ErrCode == nil || *result.ErrCode != 0 {
			return errors.New("企业微信机器人未确认接收")
		}
		return nil
	}
	if target != "erp" {
		return errors.New("请选择目标系统")
	}
	return s.post(ctx, s.ERPURL, s.ERPKey, map[string]any{"inquiry_id": i.ID, "status": i.Status, "items": i.Items, "country": i.Country, "created_at": i.CreatedAt}, nil)
}
