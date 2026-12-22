package services

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
)

type Access struct{ DB *sql.DB }
type Policy struct {
	ID                 int64
	Name, Base, Grants string
}
type Member struct {
	ID, Policy int64
	Name, Role string
}

func (p Policy) Has(k string) bool { return slices.Contains(strings.Split(p.Grants, ","), k) }
func (a *Access) List(ctx context.Context) ([]Policy, []Member, error) {
	var ps []Policy
	var us []Member
	rows, e := a.DB.QueryContext(ctx, "SELECT id,name,base,grants FROM access_policies ORDER BY name")
	if e != nil {
		return nil, nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var p Policy
		if e = rows.Scan(&p.ID, &p.Name, &p.Base, &p.Grants); e != nil {
			return nil, nil, e
		}
		ps = append(ps, p)
	}
	if e = rows.Err(); e != nil {
		return nil, nil, e
	}
	rows, e = a.DB.QueryContext(ctx, "SELECT u.id,u.name,u.role,coalesce(m.policy_id,0) FROM users u LEFT JOIN access_members m ON u.id=m.user_id WHERE u.role IN ('editor','sales') ORDER BY u.id")
	if e != nil {
		return nil, nil, e
	}
	defer rows.Close()
	for rows.Next() {
		var u Member
		if e = rows.Scan(&u.ID, &u.Name, &u.Role, &u.Policy); e != nil {
			return nil, nil, e
		}
		us = append(us, u)
	}
	return ps, us, rows.Err()
}
func (a *Access) Save(ctx context.Context, p Policy, uid int64) error {
	if uid != 0 {
		if p.ID == 0 {
			_, e := a.DB.ExecContext(ctx, "DELETE FROM access_members WHERE user_id=?", uid)
			return e
		}
		r, e := a.DB.ExecContext(ctx, "INSERT OR REPLACE INTO access_members(user_id,policy_id) SELECT u.id,p.id FROM users u JOIN access_policies p ON u.role=p.base WHERE u.id=? AND p.id=?", uid, p.ID)
		if e != nil {
			return e
		}
		if n, _ := r.RowsAffected(); n != 1 {
			return ValidationErrors{"user": "账号与角色类型不一致"}
		}
		return nil
	}
	p.Name = strings.TrimSpace(p.Name)
	allowed := map[string][]string{"editor": {"articles", "products", "media", "pages", "write"}, "sales": {"inquiries", "file", "quote", "export", "write"}}
	if p.Name == "" || len(p.Name) > 80 || allowed[p.Base] == nil {
		return ValidationErrors{"name": "请填写角色名和基础角色"}
	}
	for _, v := range strings.Split(p.Grants, ",") {
		if v != "" && !slices.Contains(allowed[p.Base], v) {
			return ValidationErrors{"permission": "权限超出基础角色范围"}
		}
	}
	_, e := a.DB.ExecContext(ctx, "INSERT INTO access_policies(name,base,grants) VALUES(?,?,?) ON CONFLICT(name,base) DO UPDATE SET grants=excluded.grants", p.Name, p.Base, p.Grants)
	return e
}
func (a *Access) Allowed(ctx context.Context, id int64, role, path, method, export string) (bool, error) {
	var p Policy
	e := a.DB.QueryRowContext(ctx, "SELECT base,grants FROM access_policies p JOIN access_members m ON m.policy_id=p.id WHERE m.user_id=?", id).Scan(&p.Base, &p.Grants)
	if errors.Is(e, sql.ErrNoRows) {
		return true, nil
	}
	if e != nil {
		return false, e
	}
	parts := strings.Split(strings.Trim(strings.TrimPrefix(path, "/admin"), "/"), "/")
	k := parts[0]
	switch k {
	case "categories":
		k = "articles"
	case "catalog":
		k = "products"
	case "inquiries", "products", "articles", "media", "pages":
	default:
		return true, nil
	}
	if role != p.Base || !p.Has(k) || method != "GET" && method != "HEAD" && !p.Has("write") {
		return false, nil
	}
	if k == "inquiries" {
		if export == "1" && !p.Has("export") {
			return false, nil
		}
		if len(parts) >= 3 && (parts[2] == "file" || parts[2] == "quote") {
			return p.Has(parts[2]), nil
		}
	}
	return true, nil
}
