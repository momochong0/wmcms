// Package jobs 定义 wmcms 的队列任务与处理器注册。
// 任务通过 webmango 的自定义进程（queue）或 `wmcms queue:work` 命令消费。
package jobs

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/momochong0/wmcms/services"
)

// PublishArticle 是“发布到期定时文章”任务名。
const PublishArticle = "article.publish"

// PublishArticlePayload 是 article.publish 任务负载。
type PublishArticlePayload struct {
	ArticleID int64 `json:"article_id"`
}

// RegisterAll 向队列注册全部内置任务处理器。
func RegisterAll(q *services.Queue, articles *services.Articles, inquiries *services.Inquiries, mailer InquiryMailer) {
	registerInquiry(q, inquiries, mailer)
	q.Register(PublishArticle, func(ctx context.Context, payload json.RawMessage) error {
		var p PublishArticlePayload
		if err := json.Unmarshal(payload, &p); err != nil {
			return fmt.Errorf("解析发布任务负载失败: %w", err)
		}
		if p.ArticleID <= 0 {
			return fmt.Errorf("无效的文章 ID: %d", p.ArticleID)
		}
		_, err := articles.PublishScheduled(ctx, p.ArticleID)
		return err
	})
}
