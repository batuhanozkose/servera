package server

import "testing"

func TestRefRe(t *testing.T) {
	cases := map[string][2]string{
		"${{Postgres.DATABASE_URL}}":     {"Postgres", "DATABASE_URL"},
		"${{ shared.API_KEY }}":          {"shared", "API_KEY"},
		"${{RAILWAY_PRIVATE_DOMAIN}}":    {"", "RAILWAY_PRIVATE_DOMAIN"},
		"${{api.example-game.com.PORT}}": {"api.example-game.com", "PORT"},
		"${{Shop - MCP.MCP_URL}}":        {"Shop - MCP", "MCP_URL"},
	}
	for in, want := range cases {
		m := refRe.FindStringSubmatch(in)
		if m == nil || m[1] != want[0] || m[2] != want[1] {
			t.Errorf("%s: got %q, want %q", in, m, want)
		}
	}
}
