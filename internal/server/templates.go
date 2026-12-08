package server

import (
	"crypto/rand"
	"math/big"

	"github.com/tayfunerbilen/servera/internal/model"
)

// Template describes a one-click database.
type Template struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	Image       string `json:"image"`
	License     string `json:"license"`
	Port        int    `json:"port"`
	MountPath   string `json:"mountPath"`
	// variables returns the service variables; values may reference the service's own
	// provided variables (e.g. its private domain) with ${{ <slug>.X }} placeholders that
	// are expanded at deploy time.
	variables func(slug string) map[string]string
	command   string
}

func password(n int) string {
	const alphabet = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	for i := range b {
		k, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			panic(err)
		}
		b[i] = alphabet[k.Int64()]
	}
	return string(b)
}

// Variable names follow Railway's templates so imported apps keep working.
var templates = []Template{
	{
		Key: "postgres", Name: "PostgreSQL", Icon: "postgres", Image: "postgres:18-alpine", License: "PostgreSQL",
		Description: "Relational database with continuous WAL archiving for point-in-time recovery and daily backups.",
		Port:        5432, MountPath: "/var/lib/postgresql",
		// Continuous WAL archiving for point-in-time recovery: every completed segment (and at
		// least one per minute, archive_timeout) is copied to a local archive that the agent
		// ships off-site. The archive lives on the same volume as the data; the off-site copy
		// is what protects against losing the disk.
		// pg_stat_statements is loaded from the start, so Health can show the slowest queries.
		command: `mkdir -p ` + walArchiveDir + ` && chown postgres:postgres ` + walArchiveDir + ` && exec docker-entrypoint.sh postgres` +
			` ` + preloadStatements + ` -c wal_level=replica -c archive_mode=on -c archive_timeout=60` +
			` -c 'archive_command=test ! -f ` + walArchiveDir + `/%f && cp %p ` + walArchiveDir + `/%f'`,
		variables: func(slug string) map[string]string {
			pw := password(32)
			return map[string]string{
				"POSTGRES_USER":     "postgres",
				"POSTGRES_PASSWORD": pw,
				"POSTGRES_DB":       "app",
				"PGDATA":            "/var/lib/postgresql/18/docker",
				"PGHOST":            "${{" + slug + ".SERVERA_PRIVATE_DOMAIN}}",
				"PGPORT":            "5432",
				"PGUSER":            "postgres",
				"PGPASSWORD":        "${{" + slug + ".POSTGRES_PASSWORD}}",
				"PGDATABASE":        "app",
				"DATABASE_URL":      "postgresql://postgres:${{" + slug + ".POSTGRES_PASSWORD}}@${{" + slug + ".SERVERA_PRIVATE_DOMAIN}}:5432/app",
			}
		},
	},
	{
		Key: "valkey", Name: "Redis (Valkey)", Icon: "redis", Image: "valkey/valkey:9-alpine", License: "BSD-3-Clause",
		Description: "Redis-compatible in-memory store (Valkey, BSD licensed). Persistence and daily backups enabled.",
		Port:        6379, MountPath: "/data",
		command: `exec valkey-server --requirepass "$REDIS_PASSWORD" --appendonly yes --save 60 1000 --dir /data`,
		variables: func(slug string) map[string]string {
			return map[string]string{
				"REDIS_PASSWORD": password(32),
				"REDISHOST":      "${{" + slug + ".SERVERA_PRIVATE_DOMAIN}}",
				"REDISPORT":      "6379",
				"REDISUSER":      "default",
				"REDISPASSWORD":  "${{" + slug + ".REDIS_PASSWORD}}",
				"REDIS_URL":      "redis://default:${{" + slug + ".REDIS_PASSWORD}}@${{" + slug + ".SERVERA_PRIVATE_DOMAIN}}:6379",
			}
		},
	},
	{
		Key: "mysql", Name: "MySQL", Icon: "mysql", Image: "mysql:8.4", License: "GPL-2.0",
		Description: "MySQL 8.4 LTS. Daily backups are enabled by default.",
		Port:        3306, MountPath: "/var/lib/mysql",
		variables: func(slug string) map[string]string {
			return map[string]string{
				"MYSQL_ROOT_PASSWORD": password(32),
				"MYSQL_DATABASE":      "app",
				"MYSQLHOST":           "${{" + slug + ".SERVERA_PRIVATE_DOMAIN}}",
				"MYSQLPORT":           "3306",
				"MYSQLUSER":           "root",
				"MYSQLPASSWORD":       "${{" + slug + ".MYSQL_ROOT_PASSWORD}}",
				"MYSQLDATABASE":       "app",
				"MYSQL_URL":           "mysql://root:${{" + slug + ".MYSQL_ROOT_PASSWORD}}@${{" + slug + ".SERVERA_PRIVATE_DOMAIN}}:3306/app",
			}
		},
	},
	{
		Key: "mongo", Name: "MongoDB", Icon: "mongo", Image: "mongo:8", License: "SSPL-1.0",
		Description: "Document database. Note: MongoDB is licensed under the SSPL.",
		Port:        27017, MountPath: "/data/db",
		variables: func(slug string) map[string]string {
			return map[string]string{
				"MONGO_INITDB_ROOT_USERNAME": "mongo",
				"MONGO_INITDB_ROOT_PASSWORD": password(32),
				"MONGOHOST":                  "${{" + slug + ".SERVERA_PRIVATE_DOMAIN}}",
				"MONGOPORT":                  "27017",
				"MONGOUSER":                  "mongo",
				"MONGOPASSWORD":              "${{" + slug + ".MONGO_INITDB_ROOT_PASSWORD}}",
				"MONGO_URL":                  "mongodb://mongo:${{" + slug + ".MONGO_INITDB_ROOT_PASSWORD}}@${{" + slug + ".SERVERA_PRIVATE_DOMAIN}}:27017",
			}
		},
	},
}

func templateByKey(key string) (Template, bool) {
	if key == "redis" {
		key = "valkey"
	}
	for _, t := range templates {
		if t.Key == key {
			return t, true
		}
	}
	return Template{}, false
}

// engineOf maps a template to the backup engine the agent understands.
func engineOf(template string) string {
	switch template {
	case "postgres":
		return "postgres"
	case "valkey", "redis":
		return "redis"
	case "mysql":
		return "mysql"
	case "mongo":
		return "mongo"
	}
	return ""
}

func (t Template) config() model.ServiceConfig {
	return model.ServiceConfig{
		Source:     model.SourceConfig{Type: model.SourceImage, Image: t.Image},
		Deploy:     model.DeployConfig{StartCommand: t.command, RestartPolicy: model.RestartAlways, DrainSeconds: 0},
		Networking: model.NetworkingConfig{Port: t.Port},
		// Durability by default: a daily logical backup kept for 14 days.
		Backup: model.BackupConfig{Schedule: "17 3 * * *", RetentionDays: 14},
	}
}
