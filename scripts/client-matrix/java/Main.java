// Typical Java clients at their defaults (see ../README.md): JDBC through HikariCP, and Jedis.
// The JVM caches a name's address for 30 s and a failed lookup for 10 s by default.
import com.zaxxer.hikari.HikariConfig;
import com.zaxxer.hikari.HikariDataSource;
import java.net.URI;
import java.sql.Connection;
import java.sql.Statement;
import java.util.concurrent.Callable;
import redis.clients.jedis.JedisPooled;

public class Main {
    static synchronized void out(String c, Throwable e) {
        String err = e == null ? null : String.valueOf(e.getMessage());
        if (err != null && err.length() > 200) err = err.substring(0, 200);
        System.out.println("{\"c\":\"" + c + "\",\"t\":" + System.currentTimeMillis() + ",\"ok\":" + (e == null)
            + (err == null ? "" : ",\"e\":\"" + err.replace("\\", "\\\\").replace("\"", "'").replace("\n", " ") + "\"") + "}");
    }

    static void loop(String name, Callable<?> fn) {
        Thread t = new Thread(() -> {
            while (true) {
                try { fn.call(); out(name, null); } catch (Throwable e) { out(name, e); }
                try { Thread.sleep(250); } catch (InterruptedException ignored) { return; }
            }
        });
        t.setDaemon(false);
        t.start();
    }

    public static void main(String[] args) throws Exception {
        URI db = URI.create(System.getenv("DATABASE_URL"));
        String[] cred = db.getUserInfo().split(":", 2);
        HikariConfig hc = new HikariConfig();
        hc.setJdbcUrl("jdbc:postgresql://" + db.getHost() + ":" + db.getPort() + db.getPath());
        hc.setUsername(cred[0]);
        hc.setPassword(cred[1]);
        hc.setConnectionTimeout(2000); // the matrix's 2 s per attempt
        HikariDataSource ds = new HikariDataSource(hc);
        loop("java-hikari", () -> {
            try (Connection c = ds.getConnection(); Statement s = c.createStatement()) {
                s.setQueryTimeout(2);
                return s.execute("select 1");
            }
        });
        for (String kind : new String[] {"mysql", "mariadb"}) {
            String raw = System.getenv(kind.toUpperCase() + "_URL");
            if (raw == null || raw.isEmpty()) continue;
            URI my = URI.create(raw);
            String[] mc = my.getUserInfo().split(":", 2);
            HikariConfig mh = new HikariConfig();
            mh.setJdbcUrl("jdbc:mysql://" + my.getHost() + ":" + my.getPort() + my.getPath() + "?allowPublicKeyRetrieval=true&useSSL=false");
            mh.setUsername(mc[0]);
            mh.setPassword(mc[1]);
            mh.setConnectionTimeout(2000);
            HikariDataSource mds = new HikariDataSource(mh);
            loop("java-hikari-" + kind, () -> {
                try (Connection c = mds.getConnection(); Statement s = c.createStatement()) {
                    s.setQueryTimeout(2);
                    return s.execute("select 1");
                }
            });
        }
        JedisPooled jedis = new JedisPooled(URI.create(System.getenv("REDIS_URL")), 2000);
        loop("java-jedis", jedis::ping);
    }
}
