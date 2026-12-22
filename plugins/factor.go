package plugins

import (
	"context"
	"database/sql"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"strconv"
	"strings"
	"time"
)

// 启用时每位用户独立配置。只保存最后使用的时间步，密钥由部署环境提供。
type SecondFactor struct {
	DB       *sql.DB
	Accounts string
}

func (s *SecondFactor) Check(ctx context.Context, id int64, code string, now time.Time) (bool, error) {
	for item := range strings.SplitSeq(s.Accounts, ";") {
		key, secret, ok := strings.Cut(strings.TrimSpace(item), "=")
		if !ok || key != strconv.FormatInt(id, 10) || len(secret) < 26 {
			continue
		}
		valid, e := totp.ValidateCustom(code, secret, now, totp.ValidateOpts{Period: 30, Skew: 0, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
		if e != nil || !valid {
			return false, nil
		}
		r, e := s.DB.ExecContext(ctx, "INSERT INTO factor_usage(user_id,step) VALUES(?,?) ON CONFLICT(user_id) DO UPDATE SET step=excluded.step WHERE step<excluded.step", id, now.Unix()/30)
		if e != nil {
			return false, e
		}
		n, e := r.RowsAffected()
		return n == 1, e
	}
	return false, nil
}
