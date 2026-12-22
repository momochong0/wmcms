package plugins

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
)

type Stock struct {
	SKU, Price, Currency string
	Stock, Updated       int64
}
type Order struct {
	Number, SKU, Status string
	Quantity, Updated   int64
}
type Exchange struct {
	Inventory []Stock
	Orders    []Order
}

func (s *Integrations) Snapshot(ctx context.Context, db *sql.DB) (Exchange, error) {
	v := Exchange{Inventory: []Stock{}, Orders: []Order{}}
	rows, e := db.QueryContext(ctx, "SELECT p.sku,coalesce(json_extract(p.details,'$.Price'),''),coalesce(json_extract(p.details,'$.Currency'),''),coalesce(i.stock,0),coalesce(i.updated,0) FROM products p LEFT JOIN erp_stock i ON p.sku=i.sku WHERE p.status='published' ORDER BY p.id")
	if e != nil {
		return v, e
	}
	defer rows.Close()
	for rows.Next() {
		var i Stock
		if e = rows.Scan(&i.SKU, &i.Price, &i.Currency, &i.Stock, &i.Updated); e != nil {
			return v, e
		}
		v.Inventory = append(v.Inventory, i)
	}
	if e = rows.Err(); e != nil {
		return v, e
	}
	rows, e = db.QueryContext(ctx, "SELECT order_no,sku,status,quantity,updated FROM erp_orders ORDER BY order_no")
	if e != nil {
		return v, e
	}
	defer rows.Close()
	for rows.Next() {
		var i Order
		if e = rows.Scan(&i.Number, &i.SKU, &i.Status, &i.Quantity, &i.Updated); e != nil {
			return v, e
		}
		v.Orders = append(v.Orders, i)
	}
	return v, rows.Err()
}
func (s *Integrations) Sync(ctx context.Context, db *sql.DB, action, raw string) error {
	var v Exchange
	switch action {
	case "pull":
		if e := s.post(ctx, s.SyncURL, s.ERPKey, map[string]string{"action": "pull"}, &v); e != nil {
			return e
		}
		if v.Inventory == nil && v.Orders == nil {
			return errors.New("ERP 未返回库存或订单")
		}
	case "push":
		out, e := s.Snapshot(ctx, db)
		if e != nil {
			return e
		}
		return s.post(ctx, s.SyncURL, s.ERPKey, map[string]any{"action": "push", "data": out}, nil)
	case "save":
		if json.Unmarshal([]byte(raw), &v) != nil {
			return errors.New("JSON 格式无效")
		}
	default:
		return errors.New("请选择同步方向")
	}
	if len(v.Inventory)+len(v.Orders) > 2000 {
		return errors.New("一次最多 2000 项")
	}
	tx, e := db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	invalid := errors.New("SKU 不存在或数量、币种、金额、时间戳、订单状态无效，已整批取消")
	price := regexp.MustCompile("^[0-9]{1,12}([.][0-9]{1,4})?$")
	currency := regexp.MustCompile("^[A-Z]{3}$")
	for _, i := range v.Inventory {
		if i.Updated <= 0 || i.Stock < 0 || !price.MatchString(i.Price) || !currency.MatchString(i.Currency) {
			return invalid
		}
		var id int64
		if e = tx.QueryRowContext(ctx, "SELECT id FROM products WHERE sku=?", i.SKU).Scan(&id); e != nil {
			return invalid
		}
		res, e := tx.ExecContext(ctx, `INSERT INTO erp_stock(sku,stock,price,currency,updated) VALUES(?,?,?,?,?) ON CONFLICT(sku) DO UPDATE SET stock=excluded.stock,price=excluded.price,currency=excluded.currency,updated=excluded.updated WHERE excluded.updated>erp_stock.updated`, i.SKU, i.Stock, i.Price, i.Currency, i.Updated)
		if e != nil {
			return e
		}
		if n, _ := res.RowsAffected(); n > 0 {
			if e = s.ApplyPrice(ctx, tx, id, i.Price, i.Currency); e != nil {
				return e
			}
		}
	}
	for _, o := range v.Orders {
		if o.Updated <= 0 || o.Quantity <= 0 || strings.TrimSpace(o.Number) == "" || len(o.Number) > 100 || !regexp.MustCompile("^(open|paid|shipped|closed|cancelled)$").MatchString(o.Status) {
			return invalid
		}
		var id int64
		if tx.QueryRowContext(ctx, "SELECT id FROM products WHERE sku=?", o.SKU).Scan(&id) != nil {
			return invalid
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO erp_orders(order_no,sku,quantity,status,updated) VALUES(?,?,?,?,?) ON CONFLICT(order_no) DO UPDATE SET sku=excluded.sku,quantity=excluded.quantity,status=excluded.status,updated=excluded.updated WHERE excluded.updated>erp_orders.updated`, o.Number, o.SKU, o.Quantity, o.Status, o.Updated); e != nil {
			return e
		}
	}
	return tx.Commit()
}
