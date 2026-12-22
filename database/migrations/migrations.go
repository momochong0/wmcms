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
		{Version: "20261223_000008", Name: "trade_extensions", Up: []string{
			"ALTER TABLE inquiries ADD COLUMN info TEXT NOT NULL DEFAULT '{}'",
			"ALTER TABLE inquiries ADD COLUMN attachment BLOB",
			"ALTER TABLE products ADD COLUMN details TEXT NOT NULL DEFAULT '{}'",
			"CREATE TABLE product_paths(slug TEXT PRIMARY KEY, product_id INTEGER NOT NULL REFERENCES products(id) ON DELETE CASCADE)",
			"CREATE TABLE deliveries(inquiry_id INTEGER NOT NULL REFERENCES inquiries(id) ON DELETE CASCADE, recipient TEXT NOT NULL COLLATE NOCASE, kind TEXT NOT NULL, sent_at INTEGER NOT NULL,PRIMARY KEY(inquiry_id,recipient,kind))",
			"CREATE TABLE documents(id INTEGER PRIMARY KEY,title TEXT NOT NULL, label TEXT NOT NULL,product_id INTEGER REFERENCES products(id) ON DELETE CASCADE, content BLOB NOT NULL, downloads INTEGER NOT NULL DEFAULT 0)",
			"CREATE TABLE content_blocks(id INTEGER PRIMARY KEY, kind TEXT NOT NULL, lang TEXT NOT NULL, slug TEXT NOT NULL,title TEXT NOT NULL, body TEXT NOT NULL, published INTEGER NOT NULL DEFAULT 0, UNIQUE(lang,kind,slug))",
			"CREATE TABLE customer_profiles(email TEXT PRIMARY KEY COLLATE NOCASE, tags TEXT NOT NULL, grade TEXT NOT NULL, owner INTEGER REFERENCES users(id) ON DELETE SET NULL)",
			"CREATE TABLE quotations(id INTEGER PRIMARY KEY,inquiry_id INTEGER NOT NULL REFERENCES inquiries(id),created_at INTEGER NOT NULL,terms TEXT NOT NULL, currency TEXT NOT NULL, lines TEXT NOT NULL)",
			"CREATE TABLE trade_metrics(day TEXT NOT NULL,event TEXT NOT NULL,subject TEXT NOT NULL,n INTEGER NOT NULL, PRIMARY KEY(day,event,subject))",
		}, Down: []string{"DROP TABLE trade_metrics", "DROP TABLE quotations", "DROP TABLE customer_profiles", "DROP TABLE content_blocks", "DROP TABLE documents", "DROP TABLE deliveries", "DROP TABLE product_paths", "ALTER TABLE products DROP COLUMN details", "ALTER TABLE inquiries DROP COLUMN attachment", "ALTER TABLE inquiries DROP COLUMN info"}},
		{Version: "20261224_000009", Name: "trade_workflows", Up: []string{
			"CREATE TABLE product_versions(product_id INTEGER REFERENCES products(id) ON DELETE CASCADE,revision INTEGER NOT NULL,snapshot TEXT NOT NULL,created INTEGER NOT NULL DEFAULT(unixepoch()),PRIMARY KEY(product_id,revision))",
			"CREATE TABLE product_trash(product_id INTEGER PRIMARY KEY REFERENCES products(id) ON DELETE CASCADE,created INTEGER NOT NULL DEFAULT(unixepoch()))",
			"CREATE TABLE client_contacts(email TEXT PRIMARY KEY COLLATE NOCASE,principal TEXT NOT NULL COLLATE NOCASE,label TEXT NOT NULL DEFAULT '')",
			"CREATE INDEX client_by_principal ON client_contacts(principal)",
			"CREATE TABLE content_versions(id INTEGER PRIMARY KEY,kind TEXT NOT NULL,object_id INTEGER NOT NULL,title TEXT NOT NULL,body TEXT NOT NULL,created INTEGER NOT NULL DEFAULT(unixepoch()))", "CREATE INDEX version_object ON content_versions(kind,object_id,id)", "CREATE TRIGGER history_article BEFORE UPDATE OF title,body ON articles WHEN OLD.title<>NEW.title OR OLD.body<>NEW.body BEGIN INSERT INTO content_versions(kind,object_id,title,body) VALUES('article',OLD.id,OLD.title,OLD.body); END", "CREATE TRIGGER history_page BEFORE UPDATE OF title,body ON pages WHEN OLD.title<>NEW.title OR OLD.body<>NEW.body BEGIN INSERT INTO content_versions(kind,object_id,title,body) VALUES('page',OLD.id,OLD.title,OLD.body); END", "CREATE TRIGGER history_block BEFORE UPDATE OF title,body ON content_blocks WHEN OLD.title<>NEW.title OR OLD.body<>NEW.body BEGIN INSERT INTO content_versions(kind,object_id,title,body) VALUES('block',OLD.id,OLD.title,OLD.body); END", "CREATE TABLE factor_usage(user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,step INTEGER NOT NULL)", "CREATE TABLE receipt_templates(id INTEGER PRIMARY KEY,zh TEXT NOT NULL,en TEXT NOT NULL)",
			"CREATE TABLE operation_alerts(topic TEXT PRIMARY KEY,day TEXT NOT NULL)",
			"CREATE TABLE translation_reviews(product_id INTEGER PRIMARY KEY REFERENCES products(id) ON DELETE CASCADE,revision INTEGER NOT NULL,reviewer TEXT NOT NULL)",
		}, Down: []string{"DROP TABLE translation_reviews", "DROP TRIGGER history_block", "DROP TRIGGER history_page", "DROP TRIGGER history_article", "DROP TABLE content_versions", "DROP TABLE factor_usage", "DROP TABLE receipt_templates", "DROP TABLE operation_alerts", "DROP TABLE client_contacts", "DROP TABLE product_trash", "DROP TABLE product_versions"}},
		{Version: "20261225_000010", Name: "commerce_management", Up: []string{
			"CREATE TABLE plugin_state(name TEXT PRIMARY KEY,enabled INTEGER NOT NULL)",
			"CREATE TABLE access_policies(id INTEGER PRIMARY KEY,name TEXT NOT NULL,base TEXT NOT NULL,grants TEXT NOT NULL,UNIQUE(name,base))",
			"CREATE TABLE access_members(user_id INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,policy_id INTEGER NOT NULL REFERENCES access_policies(id))",
			"CREATE TABLE videos(id INTEGER PRIMARY KEY,title TEXT NOT NULL,filename TEXT NOT NULL UNIQUE,published INTEGER NOT NULL)",
			"CREATE TABLE storefronts(id INTEGER PRIMARY KEY,slug TEXT NOT NULL UNIQUE,title TEXT NOT NULL,lang TEXT NOT NULL,published INTEGER NOT NULL)",
			"CREATE TABLE layouts(site_id INTEGER REFERENCES storefronts(id),slug TEXT NOT NULL,title TEXT NOT NULL,body TEXT NOT NULL,published INTEGER NOT NULL,PRIMARY KEY(site_id,slug))",
			"CREATE TABLE translations(lang TEXT NOT NULL,source TEXT NOT NULL,target TEXT NOT NULL,PRIMARY KEY(lang,source))",
			"CREATE TABLE erp_stock(sku TEXT PRIMARY KEY,stock INTEGER NOT NULL,price TEXT NOT NULL,currency TEXT NOT NULL,updated INTEGER NOT NULL)",
			"CREATE TABLE erp_orders(order_no TEXT PRIMARY KEY,sku TEXT NOT NULL,quantity INTEGER NOT NULL,status TEXT NOT NULL,updated INTEGER NOT NULL)",
			"CREATE TABLE plugin_packages(name TEXT PRIMARY KEY,version INTEGER NOT NULL,body TEXT NOT NULL,enabled INTEGER NOT NULL)",
		}, Down: []string{"DROP TABLE plugin_packages", "DROP TABLE erp_orders", "DROP TABLE erp_stock", "DROP TABLE translations", "DROP TABLE layouts", "DROP TABLE storefronts", "DROP TABLE videos", "DROP TABLE access_members", "DROP TABLE access_policies", "DROP TABLE plugin_state"}},
		{Version: "20261226_000011", Name: "single_store_and_languages", Up: []string{
			"CREATE TABLE primary_store(singleton INTEGER PRIMARY KEY CHECK(singleton=1),store_id INTEGER UNIQUE NOT NULL REFERENCES storefronts(id))",
			"INSERT INTO primary_store SELECT 1,id FROM storefronts ORDER BY published DESC,id LIMIT 1",
			"CREATE TRIGGER single_store_limit BEFORE INSERT ON storefronts WHEN EXISTS(SELECT 1 FROM primary_store) BEGIN SELECT RAISE(ABORT,'single store');END",
			"CREATE TRIGGER select_store AFTER INSERT ON storefronts BEGIN INSERT INTO primary_store VALUES(1,NEW.id);END",
			"CREATE TABLE local_seo(path TEXT NOT NULL,lang TEXT NOT NULL,title TEXT NOT NULL,description TEXT NOT NULL,keywords TEXT NOT NULL,published INTEGER NOT NULL,PRIMARY KEY(path,lang))",
			"CREATE TABLE mail_copy(kind TEXT NOT NULL,lang TEXT NOT NULL,subject TEXT NOT NULL,body TEXT NOT NULL,PRIMARY KEY(kind,lang))",
		}, Down: []string{"DROP TABLE mail_copy", "DROP TABLE local_seo", "DROP TRIGGER select_store", "DROP TRIGGER single_store_limit", "DROP TABLE primary_store"}},
	}
	return append(base, extras...)
}
