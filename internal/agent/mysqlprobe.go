package agent

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// mysqlProbeScript prints what a MySQL or MariaDB image runs and, given the volume as $1, which
// server wrote the data: MySQL keeps every version that opened it in mysql_upgrade_history (the
// last is current), MariaDB the last one in mariadb_upgrade_info (mysql_upgrade_info before 10.11).
const mysqlProbeScript = `
v=$( (mysqld --version || mariadbd --version) 2>/dev/null | head -n 1)
case "$v" in *MariaDB*) echo "flavor=mariadb" ;; "") ;; *) echo "flavor=mysql" ;; esac
echo "version=$v"
d="${1:-}"
if [ -n "$d" ]; then
  if [ -f "$d/aria_log_control" ] || [ -f "$d/mariadb_upgrade_info" ]; then
    echo "dataflavor=mariadb"
    for f in mariadb_upgrade_info mysql_upgrade_info; do [ -f "$d/$f" ] && { echo "dataversion=$(head -c 64 "$d/$f")"; break; }; done
  elif [ -f "$d/mysql.ibd" ] || [ -d "$d/mysql" ]; then
    echo "dataflavor=mysql"
    [ -f "$d/mysql_upgrade_history" ] && echo "dataversion=$(grep -o '"version":"[0-9.]*"' "$d/mysql_upgrade_history" | tail -n 1)"
  fi
fi
`

var mysqlVersionRe = regexp.MustCompile(`(\d+\.\d+\.\d+)`)

// MySQLProbe runs a MySQL or MariaDB image once against a volume, read-only (ADR 0027).
func (r *Runtime) MySQLProbe(ctx context.Context, req protocol.MySQLProbeRequest) (*protocol.MySQLProbeResult, error) {
	out, errOut, err := r.runProbe(ctx, req.Image, nil, mysqlProbeScript, req.Volume, 2*time.Minute)
	if err != nil {
		return nil, err
	}
	res := parseMySQLProbe(out)
	if res.Flavor == "" {
		msg := strings.TrimSpace(lastLines(errOut, 3))
		if msg != "" {
			msg = ": " + msg
		}
		return nil, fmt.Errorf("%s has no MySQL or MariaDB server%s", req.Image, msg)
	}
	return res, nil
}

func parseMySQLProbe(out string) *protocol.MySQLProbeResult {
	res := &protocol.MySQLProbeResult{}
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "flavor":
			res.Flavor = v
		case "version":
			res.Version = mysqlVersionRe.FindString(v)
		case "dataflavor":
			res.DataFlavor = v
		case "dataversion":
			res.DataVersion = mysqlVersionRe.FindString(v)
		}
	}
	return res
}
