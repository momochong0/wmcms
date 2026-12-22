package services

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

// 使用本机临时 SMTP 服务完整走一遍 STARTTLS，不访问外部邮件系统。
func TestSMTPNotification(t *testing.T) {
	certServer := httptest.NewTLSServer(nil)
	defer certServer.Close()
	pool := x509.NewCertPool()
	pool.AddCert(certServer.Certificate())
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan error, 1)
	go func() {
		done <- func() error {
			conn, err := listener.Accept()
			if err != nil {
				return err
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
			peer := textproto.NewConn(conn)
			reply := func(prefix, msg string) error {
				line, err := peer.ReadLine()
				if err != nil {
					return err
				}
				if !strings.HasPrefix(line, prefix) {
					return fmt.Errorf("预期 %s，收到 %s", prefix, line)
				}
				return peer.PrintfLine("%s", msg)
			}
			if err = peer.PrintfLine("220 localhost ready"); err != nil {
				return err
			}
			if err = reply("EHLO ", "250-localhost\r\n250 STARTTLS"); err != nil {
				return err
			}
			if err = reply("STARTTLS", "220 ready"); err != nil {
				return err
			}
			peer = textproto.NewConn(tls.Server(conn, certServer.TLS.Clone()))
			for _, step := range [][2]string{{"EHLO ", "250 localhost"}, {"MAIL FROM:<cms@example.org>", "250 ok"}, {"RCPT TO:<team@example.org>", "250 ok"}, {"DATA", "354 send"}} {
				if err = reply(step[0], step[1]); err != nil {
					return err
				}
			}
			body, err := peer.ReadDotBytes()
			if err != nil {
				return err
			}
			if !strings.Contains(string(body), "新询盘 #42") {
				return fmt.Errorf("缺少询盘编号")
			}
			return peer.PrintfLine("250 accepted")
		}()
	}()
	m := SMTP{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, From: "cms@example.org", To: "team@example.org"}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if err = m.send(ctx, 42, &tls.Config{ServerName: m.Host, RootCAs: pool, MinVersion: tls.VersionTLS12}); err != nil {
		t.Error(err)
	}
	select {
	case err = <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
