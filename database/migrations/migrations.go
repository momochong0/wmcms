// Package migrations 定义 wmcms 的数据库迁移（按 Version 升序执行）。
package migrations

import "github.com/momochong0/wmcms/database"

// All 返回全部迁移定义，按执行顺序排列。
func All() []database.Migration {
	return []database.Migration{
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
	}
}
