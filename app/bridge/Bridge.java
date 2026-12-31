import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;
import java.io.BufferedWriter;
import java.io.File;
import java.io.IOException;
import java.io.OutputStreamWriter;
import java.io.StringWriter;
import java.io.Writer;
import java.math.BigDecimal;
import java.net.InetSocketAddress;
import java.net.URL;
import java.net.URLClassLoader;
import java.net.URLDecoder;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.security.MessageDigest;
import java.sql.Connection;
import java.sql.DatabaseMetaData;
import java.sql.Driver;
import java.sql.PreparedStatement;
import java.sql.ResultSet;
import java.sql.ResultSetMetaData;
import java.sql.SQLException;
import java.sql.Types;
import java.util.ArrayList;
import java.util.HashMap;
import java.util.List;
import java.util.Map;
import java.util.Properties;
import java.util.ServiceLoader;
import java.util.UUID;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.Executors;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.locks.ReentrantLock;

/**
 * Lets Vowtro reach databases that only have a JDBC driver. It opens connections, runs one statement at a time and
 * describes tables. Every decision stays in Vowtro. Only Vowtro may call it, with the token both of them know.
 */
public final class Bridge {
	/** A connection that nobody used for this long is closed, and what was not committed is undone. */
	private static final long IDLE_MILLIS = 120_000;

	private static final class Session {
		final Connection connection;
		/** Held while a statement runs, so that a long one is never taken for an idle connection. */
		final ReentrantLock busy = new ReentrantLock();
		volatile long used = System.currentTimeMillis();

		Session(Connection connection) {
			this.connection = connection;
		}
	}

	private static final class Refused extends Exception {
		private static final long serialVersionUID = 1;
		final int status;

		Refused(int status, String message) {
			super(message);
			this.status = status;
		}
	}

	private interface Work {
		void run(Map<String, List<String>> form, Writer out) throws Exception;
	}

	private interface SessionWork {
		void run(Session session, Map<String, List<String>> form, Writer out) throws Exception;
	}

	private final Map<String, Session> sessions = new ConcurrentHashMap<>();
	private final List<Driver> drivers = new ArrayList<>();
	private final Properties sources = new Properties();
	private final byte[] token;

	private Bridge(String token, Path driverFolder, Path sourceFile) throws IOException {
		this.token = token.getBytes(StandardCharsets.UTF_8);
		// Each file gets a loader of its own, because vendors pack different versions of the same libraries.
		File[] files = driverFolder.toFile().listFiles((folder, name) -> name.endsWith(".jar"));
		List<URL> all = new ArrayList<>();
		for (File file : files == null ? new File[0] : files) {
			all.add(file.toURI().toURL());
			load(new URL[] {file.toURI().toURL()});
		}
		// A driver that needs files next to it only loads with all of them.
		load(all.toArray(new URL[0]));
		if (Files.exists(sourceFile)) {
			try (var in = Files.newBufferedReader(sourceFile)) {
				sources.load(in);
			}
		}
	}

	private void load(URL[] files) {
		var found = ServiceLoader.load(Driver.class, new URLClassLoader(files, ClassLoader.getPlatformClassLoader())).iterator();
		while (true) {
			try {
				if (!found.hasNext()) {
					return;
				}
				drivers.add(found.next());
			} catch (LinkageError | java.util.ServiceConfigurationError e) {
				// It is tried again together with the other files.
			}
		}
	}

	public static void main(String[] args) throws IOException {
		String token = System.getenv().getOrDefault("BRIDGE_TOKEN", "");
		if (token.length() < 16) {
			System.err.println("BRIDGE_TOKEN needs at least 16 characters.");
			System.exit(1);
		}
		var env = System.getenv();
		var bridge = new Bridge(token, Path.of(env.getOrDefault("BRIDGE_DRIVERS", "/drivers")), Path.of(env.getOrDefault("BRIDGE_SOURCES", "/config/sources.properties")));
		var server = HttpServer.create(new InetSocketAddress(Integer.parseInt(env.getOrDefault("BRIDGE_PORT", "8095"))), 0);
		server.setExecutor(Executors.newVirtualThreadPerTaskExecutor());
		server.createContext("/healthz", exchange -> {
			exchange.sendResponseHeaders(204, -1);
			exchange.close();
		});
		bridge.serve(server, "/open", bridge::open);
		bridge.serve(server, "/run", bridge.inSession(Bridge::run));
		bridge.serve(server, "/columns", bridge.inSession(Bridge::columns));
		bridge.serve(server, "/begin", bridge.inSession((session, form, out) -> session.connection.setAutoCommit(false)));
		bridge.serve(server, "/end", bridge.inSession(Bridge::end));
		bridge.serve(server, "/close", bridge::close);
		Executors.newSingleThreadScheduledExecutor(Thread.ofPlatform().daemon().factory()).scheduleWithFixedDelay(bridge::sweep, 30, 30, TimeUnit.SECONDS);
		server.start();
		System.out.println("The bridge is ready with " + bridge.drivers.size() + " drivers and " + bridge.sources.size() + " named databases.");
	}

	private void serve(HttpServer server, String path, Work work) {
		server.createContext(path, exchange -> {
			try (exchange) {
				String given = exchange.getRequestHeaders().getFirst("Authorization");
				if (!"POST".equals(exchange.getRequestMethod()) || given == null
						|| !MessageDigest.isEqual(given.getBytes(StandardCharsets.UTF_8), ("Bearer " + new String(token, StandardCharsets.UTF_8)).getBytes(StandardCharsets.UTF_8))) {
					fail(exchange, 401, "the bridge does not know this token");
					return;
				}
				var out = new Answer(exchange);
				try {
					work.run(read(exchange), out);
					out.finish();
				} catch (Refused e) {
					out.fail(e.status, e.getMessage());
				} catch (Exception | LinkageError e) {
					String message = e.getMessage() == null ? e.getClass().getSimpleName() : e.getMessage();
					out.fail(400, message.lines().findFirst().orElse("the driver gave no reason"));
				}
			}
		});
	}

	/** Holds the first lines back, so that an early mistake still gets a status of its own. */
	private static final class Answer extends Writer {
		private final HttpExchange exchange;
		private final StringWriter early = new StringWriter();
		private Writer body;

		Answer(HttpExchange exchange) {
			this.exchange = exchange;
		}

		private void begin() throws IOException {
			exchange.getResponseHeaders().set("Content-Type", "application/x-ndjson");
			exchange.sendResponseHeaders(200, 0);
			body = new BufferedWriter(new OutputStreamWriter(exchange.getResponseBody(), StandardCharsets.UTF_8), 1 << 16);
			body.write(early.toString());
		}

		@Override
		public void write(char[] text, int from, int length) throws IOException {
			if (body != null) {
				body.write(text, from, length);
				return;
			}
			early.write(text, from, length);
			if (early.getBuffer().length() > 1 << 16) {
				begin();
			}
		}

		@Override
		public void flush() {
		}

		@Override
		public void close() {
		}

		/** Without this last line, the reader knows that something is missing. */
		void finish() throws IOException {
			write("{\"end\":true}\n");
			if (body == null) {
				begin();
			}
			body.close();
		}

		void fail(int status, String message) throws IOException {
			if (body == null) {
				Bridge.fail(exchange, status, message);
				return;
			}
			body.write("{\"error\":" + quote(message) + "}\n");
			body.close();
		}
	}

	private static void fail(HttpExchange exchange, int status, String message) throws IOException {
		byte[] body = ("{\"error\":" + quote(message) + "}\n").getBytes(StandardCharsets.UTF_8);
		exchange.getResponseHeaders().set("Content-Type", "application/json");
		exchange.sendResponseHeaders(status, body.length);
		exchange.getResponseBody().write(body);
	}

	private static Map<String, List<String>> read(HttpExchange exchange) throws IOException {
		String body = new String(exchange.getRequestBody().readNBytes(1 << 20), StandardCharsets.US_ASCII);
		Map<String, List<String>> form = new HashMap<>();
		for (String pair : body.split("&")) {
			int at = pair.indexOf('=');
			if (at > 0) {
				form.computeIfAbsent(URLDecoder.decode(pair.substring(0, at), StandardCharsets.UTF_8), x -> new ArrayList<>())
						.add(URLDecoder.decode(pair.substring(at + 1), StandardCharsets.UTF_8));
			}
		}
		return form;
	}

	private static String one(Map<String, List<String>> form, String name) {
		var values = form.get(name);
		return values == null ? "" : values.get(0);
	}

	private Work inSession(SessionWork work) {
		return (form, out) -> {
			Session session = sessions.get(one(form, "session"));
			if (session == null) {
				throw new Refused(410, "this connection was closed because nothing used it");
			}
			session.busy.lock();
			try {
				work.run(session, form, out);
			} finally {
				session.used = System.currentTimeMillis();
				session.busy.unlock();
			}
		};
	}

	private void open(Map<String, List<String>> form, Writer out) throws Exception {
		String url = one(form, "url");
		String source = one(form, "source");
		if (!source.isEmpty()) {
			url = sources.getProperty(source, "");
			if (url.isEmpty()) {
				throw new Refused(404, "the bridge knows no database called " + source + "; add it to its sources.properties");
			}
		}
		var login = new Properties();
		if (!one(form, "user").isEmpty()) {
			login.setProperty("user", one(form, "user"));
			login.setProperty("password", one(form, "password"));
		}
		Connection connection = null;
		LinkageError incomplete = null;
		for (Driver driver : drivers) {
			try {
				// A driver answers null when an address is not one of its own.
				if (driver.acceptsURL(url) && (connection = driver.connect(url, login)) != null) {
					break;
				}
			} catch (LinkageError e) {
				// This one needs a file next to it. The same driver comes again further on, loaded with all of them.
				incomplete = e;
			}
		}
		if (connection == null && incomplete != null) {
			throw new Refused(404, "the driver needs one more .jar file in the drivers folder: " + incomplete.getMessage());
		}
		if (connection == null) {
			throw new Refused(404, "the bridge has no driver for this database; put the maker's .jar file into its drivers folder and start it again");
		}
		String id = UUID.randomUUID().toString();
		sessions.put(id, new Session(connection));
		DatabaseMetaData about = connection.getMetaData();
		String sign = about.getIdentifierQuoteString();
		out.write("{\"session\":" + quote(id) + ",\"quote\":" + quote(sign == null ? "" : sign.trim()) + ",\"transactions\":" + about.supportsTransactions() + "}\n");
	}

	private static void run(Session session, Map<String, List<String>> form, Writer out) throws Exception {
		try (PreparedStatement statement = session.connection.prepareStatement(one(form, "sql"))) {
			var values = form.getOrDefault("arg", List.of());
			for (int i = 0; i < values.size(); i++) {
				int at = values.get(i).indexOf(':');
				bind(statement, i + 1, Integer.parseInt(values.get(i).substring(0, at)), values.get(i).substring(at + 1));
			}
			if (!one(form, "max").isEmpty()) {
				statement.setMaxRows(Integer.parseInt(one(form, "max")));
			}
			if (!statement.execute()) {
				out.write("{\"changed\":" + statement.getUpdateCount() + "}\n");
				return;
			}
			try (ResultSet rows = statement.getResultSet()) {
				write(rows, out);
			}
		}
	}

	private static void bind(PreparedStatement statement, int at, int type, String value) throws SQLException {
		switch (type) {
			case Types.BIT, Types.BOOLEAN -> statement.setBoolean(at, value.equalsIgnoreCase("true") || value.equals("1"));
			case Types.TINYINT, Types.SMALLINT, Types.INTEGER -> statement.setInt(at, new BigDecimal(value).intValueExact());
			case Types.BIGINT -> statement.setLong(at, new BigDecimal(value).longValueExact());
			case Types.NUMERIC, Types.DECIMAL -> statement.setBigDecimal(at, new BigDecimal(value));
			case Types.REAL, Types.FLOAT, Types.DOUBLE -> statement.setDouble(at, Double.parseDouble(value));
			case Types.CHAR, Types.VARCHAR, Types.LONGVARCHAR, Types.NCHAR, Types.NVARCHAR, Types.LONGNVARCHAR, Types.CLOB, Types.NCLOB -> statement.setString(at, value);
			default -> statement.setObject(at, value, type);
		}
	}

	private static void write(ResultSet rows, Writer out) throws SQLException, IOException {
		ResultSetMetaData about = rows.getMetaData();
		var line = new StringBuilder("{\"columns\":[");
		for (int i = 1; i <= about.getColumnCount(); i++) {
			line.append(i > 1 ? "," : "").append(quote(about.getColumnLabel(i)));
		}
		out.write(line.append("]}\n").toString());
		while (rows.next()) {
			line.setLength(0);
			line.append("{\"row\":[");
			for (int i = 1; i <= about.getColumnCount(); i++) {
				line.append(i > 1 ? "," : "").append(value(rows, i, about.getColumnTypeName(i).equalsIgnoreCase("uuid") ? Types.VARCHAR : about.getColumnType(i)));
			}
			out.write(line.append("]}\n").toString());
		}
	}

	private static String value(ResultSet rows, int i, int type) throws SQLException {
		switch (type) {
			case Types.BINARY, Types.VARBINARY, Types.LONGVARBINARY, Types.BLOB -> {
				byte[] bytes = rows.getBytes(i);
				return bytes == null ? "null" : quote("(" + bytes.length + " bytes that are not text)");
			}
			case Types.BIT, Types.BOOLEAN -> {
				boolean yes = rows.getBoolean(i);
				return rows.wasNull() ? "null" : String.valueOf(yes);
			}
			case Types.TINYINT, Types.SMALLINT, Types.INTEGER, Types.BIGINT, Types.NUMERIC, Types.DECIMAL -> {
				BigDecimal number = rows.getBigDecimal(i);
				return number == null ? "null" : number.toPlainString();
			}
			default -> {
				String text = rows.getString(i);
				return text == null ? "null" : quote(text);
			}
		}
	}

	private static void columns(Session session, Map<String, List<String>> form, Writer out) throws Exception {
		DatabaseMetaData about = session.connection.getMetaData();
		String catalog = session.connection.getCatalog();
		String schema = one(form, "schema");
		if (schema.isEmpty()) {
			try {
				schema = session.connection.getSchema();
			} catch (SQLException | AbstractMethodError e) {
				schema = null;
			}
		}
		var tables = new ArrayList<String>();
		try (ResultSet found = about.getTables(catalog, schema, "%", new String[] {"TABLE", "BASE TABLE"})) {
			while (found.next()) {
				String name = found.getString("TABLE_NAME");
				if (one(form, "table").isEmpty() || one(form, "table").equals(name)) {
					tables.add(name);
				}
			}
		}
		for (String table : tables) {
			var keys = new ArrayList<String>();
			var links = new HashMap<String, String>();
			try (ResultSet found = about.getPrimaryKeys(catalog, schema, table)) {
				while (found.next()) {
					keys.add(found.getString("COLUMN_NAME"));
				}
			} catch (SQLException e) {
				// Not every database keeps keys. Vowtro then goes by the names.
			}
			try (ResultSet found = about.getImportedKeys(catalog, schema, table)) {
				while (found.next()) {
					links.putIfAbsent(found.getString("FKCOLUMN_NAME"), found.getString("PKTABLE_NAME") + "." + found.getString("PKCOLUMN_NAME"));
				}
			} catch (SQLException e) {
				// The same as above.
			}
			String wild = about.getSearchStringEscape();
			String exact = wild == null || wild.isEmpty() ? table : table.replace(wild, wild + wild).replace("_", wild + "_").replace("%", wild + "%");
			// Some drivers name an escape sign that they do not follow.
			if (!describe(about.getColumns(catalog, schema, exact, "%"), table, keys, links, out)) {
				describe(about.getColumns(catalog, schema, table, "%"), table, keys, links, out);
			}
		}
	}

	private static boolean describe(ResultSet columns, String table, List<String> keys, Map<String, String> links, Writer out) throws SQLException, IOException {
		boolean any = false;
		try (columns) {
			while (columns.next()) {
				if (!table.equals(columns.getString("TABLE_NAME"))) {
					continue;
				}
				any = true;
				String name = columns.getString("COLUMN_NAME");
				String kind = String.valueOf(columns.getString("TYPE_NAME"));
				int type = kind.equalsIgnoreCase("uuid") ? Types.VARCHAR : columns.getInt("DATA_TYPE");
				out.write("{\"table\":" + quote(table) + ",\"name\":" + quote(name) + ",\"kind\":" + quote(kind) + ",\"type\":" + type + ",\"length\":" + columns.getInt("COLUMN_SIZE")
						+ ",\"required\":" + (columns.getInt("NULLABLE") == DatabaseMetaData.columnNoNulls) + ",\"key\":" + (keys.size() == 1 && keys.contains(name))
						+ ",\"to\":" + quote(links.getOrDefault(name, "")) + "}\n");
			}
		}
		return any;
	}

	private static void end(Session session, Map<String, List<String>> form, Writer out) throws Exception {
		if ("true".equals(one(form, "commit"))) {
			session.connection.commit();
		} else {
			session.connection.rollback();
		}
		session.connection.setAutoCommit(true);
	}

	private void close(Map<String, List<String>> form, Writer out) {
		shut(sessions.remove(one(form, "session")));
	}

	private void sweep() {
		sessions.forEach((id, session) -> {
			if (session.busy.tryLock()) {
				try {
					if (System.currentTimeMillis() - session.used > IDLE_MILLIS && sessions.remove(id, session)) {
						shut(session);
					}
				} finally {
					session.busy.unlock();
				}
			}
		});
	}

	private static void shut(Session session) {
		if (session == null) {
			return;
		}
		try (Connection connection = session.connection) {
			if (!connection.getAutoCommit()) {
				connection.rollback();
			}
		} catch (SQLException e) {
			// It is gone either way.
		}
	}

	private static String quote(String text) {
		var out = new StringBuilder("\"");
		for (int i = 0; i < text.length(); i++) {
			char c = text.charAt(i);
			switch (c) {
				case '"', '\\' -> out.append('\\').append(c);
				case '\n' -> out.append("\\n");
				case '\r' -> out.append("\\r");
				case '\t' -> out.append("\\t");
				default -> {
					if (c < ' ' || c == '\u2028' || c == '\u2029') {
						out.append(String.format("\\u%04x", (int) c));
					} else {
						out.append(c);
					}
				}
			}
		}
		return out.append('"').toString();
	}
}
