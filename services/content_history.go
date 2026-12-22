package services

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"
)

var localePattern = regexp.MustCompile(`^[a-z]{2,3}(-[a-z]{2,4})?$`)

func (b Block) RTL() bool {
	lang, _, _ := strings.Cut(b.Lang, "-")
	return lang == "ar" || lang == "he" || lang == "fa" || lang == "ur"
}

type ContentVersion struct {
	ID          int64
	Title, Body string
	At          time.Time
}

func (s *Products) ContentVersions(ctx context.Context, kind string, id int64) ([]ContentVersion, error) {
	rows, e := s.db.QueryContext(ctx, "SELECT id,title,body,created FROM content_versions WHERE kind=? AND object_id=? ORDER BY id DESC", kind, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var list []ContentVersion
	for rows.Next() {
		var v ContentVersion
		var stamp int64
		if e = rows.Scan(&v.ID, &v.Title, &v.Body, &stamp); e != nil {
			return nil, e
		}
		v.At = time.Unix(stamp, 0)
		list = append(list, v)
	}
	return list, rows.Err()
}
func (s *Products) RestoreContent(ctx context.Context, kind string, id, version int64) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var title, body string
	e = tx.QueryRowContext(ctx, "SELECT title,body FROM content_versions WHERE kind=? AND object_id=? AND id=?", kind, id, version).Scan(&title, &body)
	if errors.Is(e, sql.ErrNoRows) {
		return ErrNotFound
	}
	if e != nil {
		return e
	}
	stmt := map[string]string{"article": "UPDATE articles SET title=?,body=?,excerpt='',status='draft',published_at=NULL,updated_at=unixepoch() WHERE id=? AND deleted_at IS NULL", "page": "UPDATE pages SET title=?,body=?,status='draft',updated_at=unixepoch() WHERE id=?", "block": "UPDATE content_blocks SET title=?,body=?,published=0 WHERE id=?"}[kind]
	if stmt == "" {
		return ErrNotFound
	}
	r, e := tx.ExecContext(ctx, stmt, title, body, id)
	if e != nil {
		return e
	}
	if n, _ := r.RowsAffected(); n != 1 {
		return ErrNotFound
	}
	return tx.Commit()
}
func (s *Products) SourceContent(ctx context.Context, kind string, id int64) (Block, error) {
	var b Block
	query := map[string]string{"article": "SELECT title,slug,body FROM articles WHERE id=? AND deleted_at IS NULL", "page": "SELECT title,slug,body FROM pages WHERE id=?"}[kind]
	if query == "" {
		return b, ErrNotFound
	}
	e := s.db.QueryRowContext(ctx, query, id).Scan(&b.Title, &b.Slug, &b.Body)
	if errors.Is(e, sql.ErrNoRows) {
		return b, ErrNotFound
	}
	b.Lang = "en"
	b.Kind = kind
	return b, e
}
