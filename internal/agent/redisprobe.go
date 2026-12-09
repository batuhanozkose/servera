package agent

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/tayfunerbilen/servera/internal/protocol"
)

// redisProbeScript prints what a Redis or Valkey image is and, given the volume as $1, checks the
// snapshot the server would load first with the image's own check-rdb: an RDB written by a newer
// server, or by another family, is caught here instead of in a crash loop.
const redisProbeScript = `
for b in valkey-server redis-server; do
  if command -v "$b" >/dev/null 2>&1; then echo "server=$b"; echo "version=$("$b" --version 2>/dev/null | head -n 1)"; break; fi
done
command -v bundle-docker-entrypoint.sh >/dev/null 2>&1 && echo "bundle=1"
command -v docker-entrypoint.sh >/dev/null 2>&1 && echo "entrypoint=1"
for f in /usr/lib/valkey/*.so /usr/lib/redis/modules/*.so /opt/redis-stack/lib/*.so; do [ -f "$f" ] && echo "module=$f"; done
if [ -n "${1:-}" ]; then
  d="$1"; f=""
  m=$(ls "$d"/appendonlydir/*.manifest 2>/dev/null | head -n 1)
  if [ -n "$m" ]; then
    b=$(sed -n 's/^file \([^ ]*\) seq [0-9]* type b.*/\1/p' "$m" | tail -n 1)
    [ -n "$b" ] && f="$d/appendonlydir/$b"
  fi
  [ -z "$f" ] && [ -f "$d/dump.rdb" ] && f="$d/dump.rdb"
  if [ -n "$f" ] && [ "${f%.rdb}" != "$f" ]; then
    echo "rdb=${f#$d/}"
    echo "magic=$(head -c 9 "$f" | tr -cd 'A-Za-z0-9')"
    chk=$(command -v valkey-check-rdb || command -v redis-check-rdb)
    if [ -z "$chk" ]; then echo "rdberr=the image has no check-rdb to read the data with"
    elif out=$("$chk" "$f" 2>&1); then echo "rdbok=1"
    else echo "rdberr=$(printf '%s\n' "$out" | grep -E '^\[offset [0-9]+\]' | grep -v 'Checking RDB file' | head -n 1 | sed 's/^\[offset [0-9]*\] //')"
    fi
  fi
fi
`

var redisVersionRe = regexp.MustCompile(`v=(\d+\.\d+\.\d+)`)

// RedisProbe runs a Redis or Valkey image once against a volume, read-only (ADR 0027).
func (r *Runtime) RedisProbe(ctx context.Context, req protocol.RedisProbeRequest) (*protocol.RedisProbeResult, error) {
	// check-rdb reads the whole snapshot: a large one takes a while.
	out, errOut, err := r.runProbe(ctx, req.Image, nil, redisProbeScript, req.Volume, 15*time.Minute)
	if err != nil {
		return nil, err
	}
	res := parseRedisProbe(out)
	if res.Server == "" {
		msg := strings.TrimSpace(lastLines(errOut, 3))
		if msg != "" {
			msg = ": " + msg
		}
		return nil, fmt.Errorf("%s has no Redis or Valkey server%s", req.Image, msg)
	}
	return res, nil
}

func parseRedisProbe(out string) *protocol.RedisProbeResult {
	res := &protocol.RedisProbeResult{Modules: []string{}}
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "server":
			res.Server = v
		case "version":
			if m := redisVersionRe.FindStringSubmatch(v); m != nil {
				res.Version = m[1]
			}
		case "bundle":
			res.Bundle = true
		case "entrypoint":
			res.Entrypoint = true
		case "module":
			res.Modules = append(res.Modules, v)
		case "rdb":
			res.RDB = v
		case "magic":
			res.RDBMagic = v
		case "rdbok":
			res.RDBOK = true
		case "rdberr":
			res.RDBError = strings.TrimSpace(v)
			if res.RDBError == "" {
				res.RDBError = "check-rdb could not read it"
			}
		}
	}
	sort.Strings(res.Modules)
	return res
}
