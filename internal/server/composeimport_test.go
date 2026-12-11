package server

import "testing"

func TestDatabaseVariables(t *testing.T) {
	pg, _ := templateByKey("postgres")
	base := pg.variables("db")
	got := databaseVariables("postgres", "db", base, map[string]string{
		"POSTGRES_USER": "app", "POSTGRES_PASSWORD": "s3cretpw", "PGDATA": "/elsewhere", "POSTGRES_HOST_AUTH_METHOD": "trust", "TZ": "UTC",
	})
	if got["POSTGRES_USER"] != "app" || got["POSTGRES_DB"] != "app" || got["PGUSER"] != "app" || got["PGDATABASE"] != "app" {
		t.Errorf("the database is named after its user, and the derived names follow: %v", got)
	}
	if got["POSTGRES_PASSWORD"] != "s3cretpw" || got["TZ"] != "UTC" || got["PGDATA"] == "/elsewhere" || got["POSTGRES_HOST_AUTH_METHOD"] != "" {
		t.Errorf("the file's password and settings, Servera's data directory, never trust: %v", got)
	}
	if got["DATABASE_URL"] != "postgresql://app:${{db.POSTGRES_PASSWORD}}@${{db.SERVERA_PRIVATE_DOMAIN}}:5432/app" {
		t.Errorf("DATABASE_URL: %s", got["DATABASE_URL"])
	}
	// No credentials in the file: the generated password stays, and the official defaults apply.
	got = databaseVariables("postgres", "db", pg.variables("db"), map[string]string{"POSTGRES_PASSWORD": ""})
	if got["POSTGRES_PASSWORD"] == "" || got["POSTGRES_USER"] != "postgres" || got["POSTGRES_DB"] != "postgres" {
		t.Errorf("defaults: %v", got)
	}

	my, _ := templateByKey("mariadb")
	got = databaseVariables("mariadb", "maria", my.variables("maria"), map[string]string{
		"MARIADB_ROOT_PASSWORD": "rootpw123", "MARIADB_DATABASE": "wp", "MARIADB_ALLOW_EMPTY_ROOT_PASSWORD": "yes",
	})
	if got["MYSQL_ROOT_PASSWORD"] != "rootpw123" || got["MYSQL_DATABASE"] != "wp" || got["MYSQLDATABASE"] != "wp" ||
		got["MARIADB_ALLOW_EMPTY_ROOT_PASSWORD"] != "" || got["MARIADB_ROOT_PASSWORD"] != "" {
		t.Errorf("MariaDB's names become the template's: %v", got)
	}
}

func TestExposedPort(t *testing.T) {
	if p := exposedPort(map[string]struct{}{"8080/tcp": {}, "53/udp": {}, "9000/tcp": {}}); p != 8080 {
		t.Errorf("lowest TCP port: %d", p)
	}
	if p := exposedPort(nil); p != 0 {
		t.Errorf("none: %d", p)
	}
}
