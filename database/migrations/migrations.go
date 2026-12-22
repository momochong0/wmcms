// Package migrations 定义 wmcms 的数据库迁移（按 Version 升序执行）。
package migrations

import "github.com/momochong0/wmcms/database"

// extras 保存由 make:migration 生成并在 init() 中注册的额外迁移。
var extras []database.Migration

// Register 注册额外迁移（供生成器创建的文件在 init() 中调用）。
func Register(ms ...database.Migration) {
	extras = append(extras, ms...)
}

// All 返回全部迁移定义，按执行顺序排列（基础迁移在前，生成的迁移随后）。
func All() []database.Migration {
	base := []database.Migration{
		{
			Version: "20261220_000001",
			Name:    "create_users_table",
			Up: []string{
				`CREATE TABLE users (
					id INTEGER PRIMARY KEY AUTOINCREMENT,
					name TEXT NOT NULL,
					email TEXT NOT NULL COLLATE NOCASE UNIQUE,
					password_hash TEXT NOT NULL,
					role TEXT NOT NULL DEFAULT 'editor',
					active INTEGER NOT NULL DEFAULT 1,
					last_login_at INTEGER,
					created_at INTEGER NOT NULL,
					updated_at INTEGER NOT NULL
				)`,
			},
			Down: []string{`DROP TABLE IF EXISTS users`},
		},
		{
			Version: "20261220_000002",
			Name:    "create_content_tables",
			Up: []string{
				`CREATE TABLE categories (
					id INTEGER PRIMARY KEY AUTOINCREMENT,
					name TEXT NOT NULL,
					slug TEXT NOT NULL UNIQUE,
					description TEXT NOT NULL DEFAULT '',
					sort_order INTEGER NOT NULL DEFAULT 0,
					created_at INTEGER NOT NULL,
					updated_at INTEGER NOT NULL
				)`,
				`CREATE TABLE tags (
					id INTEGER PRIMARY KEY AUTOINCREMENT,
					name TEXT NOT NULL,
					slug TEXT NOT NULL UNIQUE,
					created_at INTEGER NOT NULL
				)`,
				`CREATE TABLE articles (
					id INTEGER PRIMARY KEY AUTOINCREMENT,
					title TEXT NOT NULL,
					slug TEXT NOT NULL UNIQUE,
					excerpt TEXT NOT NULL DEFAULT '',
					body TEXT NOT NULL DEFAULT '',
					cover_image TEXT NOT NULL DEFAULT '',
					status TEXT NOT NULL DEFAULT 'draft',
					category_id INTEGER REFERENCES categories(id) ON DELETE SET NULL,
					author_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
					views INTEGER NOT NULL DEFAULT 0,
					published_at INTEGER,
					created_at INTEGER NOT NULL,
					updated_at INTEGER NOT NULL
				)`,
				`CREATE INDEX idx_articles_status_published ON articles(status, published_at)`,
				`CREATE INDEX idx_articles_category ON articles(category_id)`,
				`CREATE INDEX idx_articles_author ON articles(author_id)`,
				`CREATE TABLE article_tags (
					article_id INTEGER NOT NULL REFERENCES articles(id) ON DELETE CASCADE,
					tag_id INTEGER NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
					PRIMARY KEY (article_id, tag_id)
				)`,
				`CREATE INDEX idx_article_tags_tag ON article_tags(tag_id)`,
				`CREATE TABLE pages (
					id INTEGER PRIMARY KEY AUTOINCREMENT,
					title TEXT NOT NULL,
					slug TEXT NOT NULL UNIQUE,
					body TEXT NOT NULL DEFAULT '',
					status TEXT NOT NULL DEFAULT 'draft',
					show_in_nav INTEGER NOT NULL DEFAULT 0,
					sort_order INTEGER NOT NULL DEFAULT 0,
					created_at INTEGER NOT NULL,
					updated_at INTEGER NOT NULL
				)`,
			},
			Down: []string{
				`DROP TABLE IF EXISTS pages`,
				`DROP TABLE IF EXISTS article_tags`,
				`DROP TABLE IF EXISTS articles`,
				`DROP TABLE IF EXISTS tags`,
				`DROP TABLE IF EXISTS categories`,
			},
		},
		{
			Version: "20261220_000003",
			Name:    "create_settings_and_media_tables",
			Up: []string{
				`CREATE TABLE settings (
					"key" TEXT PRIMARY KEY,
					value TEXT NOT NULL DEFAULT '',
					updated_at INTEGER NOT NULL
				)`,
				`CREATE TABLE media (
					id INTEGER PRIMARY KEY AUTOINCREMENT,
					filename TEXT NOT NULL UNIQUE,
					original_name TEXT NOT NULL DEFAULT '',
					mime TEXT NOT NULL,
					size INTEGER NOT NULL DEFAULT 0,
					uploaded_by INTEGER REFERENCES users(id) ON DELETE SET NULL,
					created_at INTEGER NOT NULL
				)`,
				`CREATE INDEX idx_media_created_at ON media(created_at)`,
			},
			Down: []string{
				`DROP TABLE IF EXISTS media`,
				`DROP TABLE IF EXISTS settings`,
			},
		},
		{
			Version: "20261220_000004",
			Name:    "create_jobs_table",
			Up: []string{
				`CREATE TABLE jobs (
					id INTEGER PRIMARY KEY AUTOINCREMENT,
					queue TEXT NOT NULL DEFAULT 'default',
					job TEXT NOT NULL,
					payload TEXT NOT NULL DEFAULT '{}',
					attempts INTEGER NOT NULL DEFAULT 0,
					max_attempts INTEGER NOT NULL DEFAULT 3,
					available_at INTEGER NOT NULL,
					reserved_at INTEGER,
					failed_at INTEGER,
					last_error TEXT NOT NULL DEFAULT '',
					created_at INTEGER NOT NULL,
					updated_at INTEGER NOT NULL
				)`,
				`CREATE INDEX idx_jobs_claim ON jobs(queue, reserved_at, failed_at, available_at)`,
				`CREATE INDEX idx_jobs_failed ON jobs(failed_at)`,
			},
			Down: []string{`DROP TABLE IF EXISTS jobs`},
		},
		{
			Version: "20261220_000005",
			Name:    "create_platform_tables",
			Up: []string{
				`CREATE TABLE cache (
					"key" TEXT PRIMARY KEY,
					"value" BLOB NOT NULL,
					"expires_at" INTEGER NOT NULL DEFAULT 0
				)`,
				`CREATE INDEX idx_cache_expires_at ON cache(expires_at)`,
				`CREATE TABLE admin_sessions (
					id TEXT PRIMARY KEY,
					user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
					ip TEXT NOT NULL DEFAULT '',
					user_agent TEXT NOT NULL DEFAULT '',
					remember INTEGER NOT NULL DEFAULT 0,
					remember_selector TEXT NOT NULL DEFAULT '',
					last_activity_at INTEGER NOT NULL,
					created_at INTEGER NOT NULL,
					revoked_at INTEGER
				)`,
				`CREATE INDEX idx_admin_sessions_user ON admin_sessions(user_id, revoked_at)`,
				`CREATE INDEX idx_admin_sessions_activity ON admin_sessions(last_activity_at)`,
				`CREATE TABLE remember_tokens (
					id INTEGER PRIMARY KEY AUTOINCREMENT,
					user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
					selector TEXT NOT NULL UNIQUE,
					token_hash TEXT NOT NULL,
					ip TEXT NOT NULL DEFAULT '',
					user_agent TEXT NOT NULL DEFAULT '',
					last_used_at INTEGER,
					expires_at INTEGER NOT NULL,
					created_at INTEGER NOT NULL
				)`,
				`CREATE INDEX idx_remember_tokens_user ON remember_tokens(user_id)`,
				`CREATE INDEX idx_remember_tokens_expires ON remember_tokens(expires_at)`,
				`CREATE TABLE audit_logs (
					id INTEGER PRIMARY KEY AUTOINCREMENT,
					user_id INTEGER REFERENCES users(id) ON DELETE SET NULL,
					user_name TEXT NOT NULL DEFAULT '',
					action TEXT NOT NULL,
					description TEXT NOT NULL DEFAULT '',
					subject_type TEXT NOT NULL DEFAULT '',
					subject_id INTEGER,
					ip TEXT NOT NULL DEFAULT '',
					user_agent TEXT NOT NULL DEFAULT '',
					created_at INTEGER NOT NULL
				)`,
				`CREATE INDEX idx_audit_logs_created ON audit_logs(created_at)`,
				`CREATE INDEX idx_audit_logs_user ON audit_logs(user_id)`,
				`CREATE INDEX idx_audit_logs_action ON audit_logs(action)`,
				`CREATE TABLE notifications (
					id INTEGER PRIMARY KEY AUTOINCREMENT,
					user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
					type TEXT NOT NULL DEFAULT 'info',
					title TEXT NOT NULL,
					body TEXT NOT NULL DEFAULT '',
					url TEXT NOT NULL DEFAULT '',
					read_at INTEGER,
					created_at INTEGER NOT NULL
				)`,
				`CREATE INDEX idx_notifications_user ON notifications(user_id, read_at)`,
				`CREATE INDEX idx_notifications_created ON notifications(created_at)`,
				`ALTER TABLE articles ADD COLUMN deleted_at INTEGER`,
				`CREATE INDEX idx_articles_deleted_at ON articles(deleted_at)`,
			},
			Down: []string{
				`DROP INDEX IF EXISTS idx_articles_deleted_at`,
				`ALTER TABLE articles DROP COLUMN deleted_at`,
				`DROP INDEX IF EXISTS idx_notifications_created`,
				`DROP INDEX IF EXISTS idx_notifications_user`,
				`DROP TABLE IF EXISTS notifications`,
				`DROP INDEX IF EXISTS idx_audit_logs_action`,
				`DROP INDEX IF EXISTS idx_audit_logs_user`,
				`DROP INDEX IF EXISTS idx_audit_logs_created`,
				`DROP TABLE IF EXISTS audit_logs`,
				`DROP INDEX IF EXISTS idx_remember_tokens_expires`,
				`DROP INDEX IF EXISTS idx_remember_tokens_user`,
				`DROP TABLE IF EXISTS remember_tokens`,
				`DROP INDEX IF EXISTS idx_admin_sessions_activity`,
				`DROP INDEX IF EXISTS idx_admin_sessions_user`,
				`DROP TABLE IF EXISTS admin_sessions`,
				`DROP INDEX IF EXISTS idx_cache_expires_at`,
				`DROP TABLE IF EXISTS cache`,
			},
		},
		{
			Version: "20261221_000006",
			Name:    "create_products_and_inquiries",
			Up: []string{
				`CREATE TABLE products (
					id INTEGER PRIMARY KEY AUTOINCREMENT,
					name TEXT NOT NULL, model TEXT NOT NULL, sku TEXT NOT NULL UNIQUE COLLATE NOCASE,
					description TEXT NOT NULL, specs TEXT NOT NULL, units TEXT NOT NULL,
					moq INTEGER NOT NULL CHECK(moq > 0), lead_time TEXT NOT NULL, origin TEXT NOT NULL,
					terms TEXT NOT NULL, status TEXT NOT NULL CHECK(status IN ('draft','published','offline')),
					revision INTEGER NOT NULL DEFAULT 1
				)`,
				`CREATE INDEX idx_products_status ON products(status,id)`,
				`CREATE TABLE inquiry_baskets (
					owner TEXT PRIMARY KEY, token TEXT NOT NULL UNIQUE, items TEXT NOT NULL, updated_at INTEGER NOT NULL
				)`,
				`CREATE TABLE inquiries (
					id INTEGER PRIMARY KEY AUTOINCREMENT, owner TEXT NOT NULL, token TEXT NOT NULL UNIQUE,
					name TEXT NOT NULL, email TEXT NOT NULL, company TEXT NOT NULL, country TEXT NOT NULL,
					message TEXT NOT NULL, items TEXT NOT NULL, created_at INTEGER NOT NULL,
					status TEXT NOT NULL DEFAULT 'new', mail_job_id INTEGER, sent_at INTEGER
				)`,
			},
			Down: []string{
				`DELETE FROM jobs WHERE job='inquiry.notify'`,
				`DROP TABLE inquiries`,
				`DROP TABLE inquiry_baskets`,
				`DROP TABLE products`,
			},
		},
		{
			Version: "20261222_000007", Name: "catalog_and_customer_followup",
			Up: []string{
				`CREATE TABLE catalog(id INTEGER PRIMARY KEY AUTOINCREMENT,kind TEXT NOT NULL,name TEXT NOT NULL,english TEXT NOT NULL,parent_id INTEGER REFERENCES catalog(id),fields TEXT NOT NULL,UNIQUE(kind,name))`,
				`CREATE TABLE product_images(product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE,media_id INTEGER NOT NULL REFERENCES media(id) ON DELETE CASCADE,position INTEGER NOT NULL,PRIMARY KEY(product_id,media_id))`,
				`ALTER TABLE products ADD COLUMN category_id INTEGER REFERENCES catalog(id)`,
				`ALTER TABLE products ADD COLUMN brand_id INTEGER REFERENCES catalog(id)`,
				`ALTER TABLE products ADD COLUMN template_id INTEGER REFERENCES catalog(id)`,
				`ALTER TABLE products ADD COLUMN parameters TEXT NOT NULL DEFAULT ''`,
				`ALTER TABLE products ADD COLUMN en_name TEXT NOT NULL DEFAULT ''`,
				`ALTER TABLE products ADD COLUMN en_description TEXT NOT NULL DEFAULT ''`,
				`ALTER TABLE products ADD COLUMN en_lead TEXT NOT NULL DEFAULT ''`,
				`ALTER TABLE products ADD COLUMN en_origin TEXT NOT NULL DEFAULT ''`,
				`ALTER TABLE products ADD COLUMN en_terms TEXT NOT NULL DEFAULT ''`,
				`ALTER TABLE inquiries ADD COLUMN agent_id INTEGER REFERENCES users(id) ON DELETE SET NULL`,
				`ALTER TABLE inquiries ADD COLUMN due_at INTEGER`,
				`ALTER TABLE inquiries ADD COLUMN reminded_at INTEGER`,
				`ALTER TABLE inquiries ADD COLUMN source TEXT NOT NULL DEFAULT ''`,
				`ALTER TABLE inquiries ADD COLUMN campaign TEXT NOT NULL DEFAULT ''`,
				`CREATE INDEX idx_basket_expiry ON inquiry_baskets(updated_at)`,
				`CREATE INDEX idx_inquiry_due ON inquiries(due_at,reminded_at)`,
				`CREATE INDEX idx_inquiry_email ON inquiries(email COLLATE NOCASE)`,
				`CREATE TABLE followups(id INTEGER PRIMARY KEY,inquiry_id INTEGER NOT NULL REFERENCES inquiries(id) ON DELETE CASCADE,author TEXT NOT NULL,note TEXT NOT NULL,created_at INTEGER NOT NULL)`,
				`CREATE INDEX idx_followups_inquiry ON followups(inquiry_id,id)`,
				`CREATE TABLE customer_notes(email TEXT PRIMARY KEY COLLATE NOCASE,note TEXT NOT NULL)`,
			}, Down: []string{
				`DROP TABLE customer_notes`, `DROP TABLE followups`, `DROP INDEX idx_inquiry_email`, `DROP INDEX idx_inquiry_due`, `DROP INDEX idx_basket_expiry`,
				`ALTER TABLE inquiries DROP COLUMN campaign`,
				`ALTER TABLE inquiries DROP COLUMN source`,
				`ALTER TABLE inquiries DROP COLUMN reminded_at`,
				`ALTER TABLE inquiries DROP COLUMN due_at`,
				`ALTER TABLE inquiries DROP COLUMN agent_id`,
				`ALTER TABLE products DROP COLUMN parameters`,
				`ALTER TABLE products DROP COLUMN en_name`,
				`ALTER TABLE products DROP COLUMN en_description`,
				`ALTER TABLE products DROP COLUMN en_lead`,
				`ALTER TABLE products DROP COLUMN en_origin`,
				`ALTER TABLE products DROP COLUMN en_terms`,
				`ALTER TABLE products DROP COLUMN template_id`,
				`ALTER TABLE products DROP COLUMN category_id`,
				`ALTER TABLE products DROP COLUMN brand_id`,
				`DROP TABLE product_images`, `DROP TABLE catalog`,
			}},
	}
	return append(base, extras...)
}
