package services

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"time"
)

// SMTP 只发送编号，不把客户资料、用户输入或登录凭据写入邮件或队列日志。
type SMTP struct {
	Host, User, Password, From, To string
	subject, body                  string
	Port                           int
}

func (m SMTP) Deliver(ctx context.Context, id int64, to, subject, body string) error {
	m.To = to
	m.subject = subject
	m.body = body
	return m.Send(ctx, id)
}
func (m SMTP) Send(ctx context.Context, id int64) error {
	return m.send(ctx, id, &tls.Config{ServerName: m.Host, MinVersion: tls.VersionTLS12})
}

func (m SMTP) send(ctx context.Context, id int64, config *tls.Config) error {
	for _, addr := range []string{m.From, m.To} {
		a, err := mail.ParseAddress(addr)
		if err != nil || a.Address != addr {
			return errors.New("请检查通知邮件地址配置")
		}
	}
	if m.Host == "" || m.Port < 1 || m.Port > 65535 {
		return errors.New("请检查 SMTP 主机和端口配置")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	conn, err := new(net.Dialer).DialContext(ctx, "tcp", net.JoinHostPort(m.Host, strconv.Itoa(m.Port)))
	if err != nil {
		return errors.New("SMTP 连接失败")
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err = conn.SetDeadline(deadline); err != nil {
		return err
	}

	if m.Port == 465 {
		conn = tls.Client(conn, config)
	}
	client, err := smtp.NewClient(conn, m.Host)
	if err != nil {
		return errors.New("SMTP 握手失败")
	}
	defer client.Close()
	if m.Port != 465 {
		if err = client.StartTLS(config); err != nil {
			return errors.New("SMTP 安全连接失败")
		}
	}
	if m.User != "" {
		if err = client.Auth(smtp.PlainAuth("", m.User, m.Password, m.Host)); err != nil {
			return errors.New("SMTP 认证失败")
		}
	}
	if client.Mail(m.From) != nil || client.Rcpt(m.To) != nil {
		return errors.New("SMTP 邮件地址被拒绝")
	}
	w, err := client.Data()
	if err != nil {
		return errors.New("SMTP 无法开始投递")
	}
	if m.subject == "" {
		m.subject = fmt.Sprintf("新询盘 #%d", id)
		m.body = fmt.Sprintf("收到新询盘 #%d，请登录 WMCMS 后台查看。", id)
	}
	subject := mime.QEncoding.Encode("UTF-8", m.subject)
	_, err = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nDate: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n", m.From, m.To, time.Now().Format(time.RFC1123Z), subject, m.body)
	if err != nil || w.Close() != nil {
		return errors.New("SMTP 投递失败")
	}
	return nil
}
