package plugins

import (
	"context"
	"github.com/momochong0/wmcms/models"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocalIntegration(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		if strings.Contains(string(data), "private@example.org") {
			t.Error("不应传递客户邮箱")
		}
		switch r.URL.Path {
		case "/ai":
			io.WriteString(w, `{"choices":[{"message":{"content":"Draft"}}]}`)
		case "/chat":
			io.WriteString(w, `{"errcode":0}`)
		case "/erp":
			w.WriteHeader(204)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	s := Integrations{Transport: srv.Client().Transport, Model: "test", AIURL: srv.URL + "/ai", ERPURL: srv.URL + "/erp", ChatURL: srv.URL + "/chat"}
	ctx := context.Background()
	if v, e := s.Draft(ctx, "test", "en", "translate"); e != nil || v != "Draft" {
		t.Fatal(e, v)
	}
	for _, target := range []string{"erp", "chat"} {
		if e := s.Send(ctx, models.Inquiry{ID: 12, Contact: models.Contact{Email: "private@example.org"}}, target); e != nil {
			t.Fatal(e)
		}
	}
}
