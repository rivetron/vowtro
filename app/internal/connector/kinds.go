package connector

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// Kind is one product that Vowtro can work with. Adding a product starts with a line in kinds.
type Kind struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Group string `json:"group"`
	// Form says which settings it needs: tables, keys, topics, series, http, webhook or manual.
	Form string `json:"form"`
	// Address is an example, and Schemes are what an address may start with.
	Address string   `json:"address"`
	Schemes []string `json:"-"`
	Port    string   `json:"-"`
	// Note says in a sentence what differs from the usual, such as a limit.
	Note string `json:"note"`
	// Untried means that Vowtro was only built from the maker's documentation, and never ran against a real one.
	Untried bool `json:"untried"`
	// Words are other names that people search for.
	Words string `json:"words"`
	// Bridge means that it is reached through the Java bridge.
	Bridge bool `json:"bridge"`
	// Lists means that Vowtro can look into its sets and hashes, and Keyed that it can remove a person from a topic.
	Lists bool `json:"lists"`
	Keyed bool `json:"keyed"`
	// Looks means that Vowtro can look at what columns hold, when that is allowed.
	Looks bool `json:"looks"`

	// cloud services are always reached with encryption.
	cloud bool
	open  func(n network, k Kind, dsn string) (opener, address, error)
	make  func(raw json.RawMessage, opts Options, k Kind) (Connector, error)
}

type opener func(ctx context.Context) (store, error)

const (
	groupSQL       = "Databases"
	groupWarehouse = "Warehouses and analytics"
	groupDocuments = "Documents, search and vectors"
	groupKeys      = "Caches and settings"
	groupMessages  = "Queues and streams"
	groupSeries    = "Time series"
	groupOther     = "Anything else"
)

var kinds []Kind

func init() {
	kinds = slices.Concat(sqlKinds, bridgeKinds, documentKinds, keyKinds, messageKinds, seriesKinds, otherKinds)
	for i, k := range kinds {
		kinds[i].Looks = k.Form == "tables" && (k.Group != groupDocuments || k.ID == "mongodb")
	}
}

// Kinds lists every kind of system.
func Kinds() []Kind { return kinds }

func FindKind(id string) (Kind, bool) {
	i := slices.IndexFunc(kinds, func(k Kind) bool { return k.ID == id })
	if i < 0 {
		return Kind{}, false
	}
	return kinds[i], true
}

// IsDatabase says whether Vowtro reads and changes rows of this kind of system directly, by rules for each field.
func IsDatabase(id string) bool {
	k, ok := FindKind(id)
	return ok && k.Form == "tables"
}

// CanLookInside says whether Vowtro can look at rows of this kind of system for personal data.
func CanLookInside(id string) bool {
	k, _ := FindKind(id)
	return k.Looks
}

// postgres says whether Vowtro's own code for Postgres works with this product.
func (k Kind) postgres() bool { return slices.Contains(k.Schemes, "postgres") }

// DatabaseKinds lists the kinds for which IsDatabase is true.
func DatabaseKinds() []string { return kindsWith("tables") }

// GetsEverything says whether a system is told every identifier of a person, and not only the one it looks people up by.
func GetsEverything(id string) bool {
	k, _ := FindKind(id)
	return k.Form == "webhook" || k.Form == "topics"
}

// OnlyAsks says whether a system is sent messages, so that it cannot be asked anything.
func OnlyAsks(id string) bool { return slices.Contains(QueueKinds(), id) }

// QueueKinds lists the kinds for which OnlyAsks is true.
func QueueKinds() []string { return kindsWith("topics") }

func kindsWith(form string) []string {
	var out []string
	for _, k := range kinds {
		if k.Form == form {
			out = append(out, k.ID)
		}
	}
	return out
}

func Open(kind string, config json.RawMessage, opts Options) (Connector, error) {
	k, ok := FindKind(kind)
	switch {
	case !ok || kind == "manual":
		return nil, ErrUnsupported
	}
	config, err := opts.fillConfig(config)
	if err != nil {
		return nil, err
	}
	if k.make != nil {
		return k.make(config, opts, k)
	}
	return newTables(config, opts, k)
}

// kindAt tells from an address which kind of database it is. Products that speak another one's language count as that one.
func kindAt(dsn string) (Kind, bool) {
	scheme, _, ok := strings.Cut(strings.TrimSpace(dsn), "://")
	if !ok {
		return Kind{}, false
	}
	i := slices.IndexFunc(kinds, func(k Kind) bool { return k.Form == "tables" && slices.Contains(k.Schemes, strings.ToLower(scheme)) })
	if i < 0 {
		return Kind{}, false
	}
	return kinds[i], true
}

// KindOf is the kind of system to make for a database at this address.
func KindOf(dsn string) (string, error) {
	if k, ok := kindAt(dsn); ok {
		return k.ID, nil
	}
	return "", errors.New("start the address with the kind of database, such as postgres://, mysql://, mongodb:// or sqlserver://")
}

var (
	postgresSchemes = []string{"postgres", "postgresql"}
	mysqlSchemes    = []string{"mysql"}
)

const (
	postgresAddress = "postgres://user:password@host:5432/shop?sslmode=require"
	mysqlAddress    = "mysql://user:password@host:3306/shop?tls=true"
)

func likePostgres(id, name, port, group, note string, untried bool) Kind {
	return Kind{ID: id, Name: name, Group: group, Form: "tables", Address: strings.Replace(strings.Replace(postgresAddress, "5432", port, 1), "postgres", id, 1), Schemes: append([]string{id}, postgresSchemes...),
		Port: port, Note: note, Untried: untried, make: newPostgres}
}

func likeMySQL(id, name, port, group, note string, untried bool) Kind {
	return Kind{ID: id, Name: name, Group: group, Form: "tables", Address: strings.Replace(strings.Replace(mysqlAddress, "3306", port, 1), "mysql", id, 1), Schemes: append([]string{id}, mysqlSchemes...),
		Port: port, Note: note, Untried: untried, open: openMySQL}
}

const noTransactions = "There are no transactions over several tables, so if a step stops halfway, Vowtro tries again until all of it is done."

var sqlKinds = []Kind{
	{ID: "postgres", Name: "PostgreSQL", Group: groupSQL, Form: "tables", Address: postgresAddress, Schemes: postgresSchemes, Port: "5432",
		Words: "postgres supabase neon rds aurora timescale alloydb cloud sql crunchy citus", make: newPostgres},
	{ID: "mysql", Name: "MySQL", Group: groupSQL, Form: "tables", Address: mysqlAddress, Schemes: mysqlSchemes, Port: "3306",
		Words: "planetscale aurora rds percona vitess cloud sql", open: openMySQL},
	likeMySQL("mariadb", "MariaDB", "3306", groupSQL, "", false),
	{ID: "sqlserver", Name: "SQL Server", Group: groupSQL, Form: "tables", Address: "sqlserver://user:password@host:1433/shop?tls=true",
		Schemes: []string{"sqlserver", "mssql"}, Port: "1433", Words: "microsoft azure sql mssql", open: openSQLServer},
	{ID: "oracle", Name: "Oracle Database", Group: groupSQL, Form: "tables", Address: "oracle://user:password@host:1521/service?tls=true",
		Schemes: []string{"oracle"}, Port: "1521", Note: "Names of tables and columns are usually in capitals.", open: openOracle},
	likePostgres("cockroachdb", "CockroachDB", "26257", groupSQL, "", false),
	likePostgres("yugabytedb", "YugabyteDB", "5433", groupSQL, "", false),
	likeMySQL("tidb", "TiDB", "4000", groupSQL, "", false),
	likeMySQL("oceanbase", "OceanBase", "2881", groupSQL, "For its MySQL mode.", true),
	likeMySQL("goldendb", "GoldenDB", "3306", groupSQL, "", true),
	{ID: "turso", Name: "Turso and libSQL", Group: groupSQL, Form: "tables", Address: "libsql://:token@shop-acme.turso.io?tls=true",
		Schemes: []string{"libsql", "turso"}, Port: "443", Words: "sqlite", Note: noTransactions,
		open: overWeb(&sqliteDialect, func(w *web) error { w.bearer(); return nil }, runTurso)},
	{ID: "rqlite", Name: "rqlite", Group: groupSQL, Form: "tables", Address: "rqlite://user:password@host:4001?tls=true",
		Schemes: []string{"rqlite"}, Port: "4001", Words: "sqlite", Note: noTransactions,
		open: overWeb(&sqliteDialect, func(w *web) error { w.basic(); return nil }, runRqlite)},
	{ID: "d1", Name: "Cloudflare D1", Group: groupSQL, Form: "tables", Address: "d1://account-id:token@api.cloudflare.com/database-id",
		Schemes: []string{"d1"}, Port: "443", Words: "sqlite", Note: noTransactions, Untried: true, cloud: true,
		open: overWeb(&sqliteDialect, func(w *web) error { w.bearer(); return nil }, runD1)},
	{ID: "spanner", Name: "Google Cloud Spanner", Group: groupSQL, Form: "tables", Address: "spanner://key:service-account-key-in-base64@project/instance/shop",
		Schemes: []string{"spanner"}, Port: "443", cloud: true, open: openSpanner},
	likePostgres("opengauss", "openGauss", "5432", groupSQL, "The user's password has to be stored with MD5, which other Postgres tools need as well.", false),
	likePostgres("gaussdb", "GaussDB", "8000", groupSQL, "", true),
	likePostgres("kingbase", "KingbaseES", "54321", groupSQL, "", true),
	likePostgres("highgo", "HighGo", "5866", groupSQL, "", true),
	likePostgres("vastbase", "Vastbase", "5432", groupSQL, "", true),
	likePostgres("uxdb", "UXDB", "52025", groupSQL, "", true),
	likePostgres("gbase8c", "GBase 8c", "5432", groupSQL, "", true),
	likePostgres("kwdb", "KWDB", "26257", groupSQL, "", true),

	{ID: "clickhouse", Name: "ClickHouse", Group: groupWarehouse, Form: "tables", Address: "clickhouse://user:password@host:8443/shop?tls=true",
		Schemes: []string{"clickhouse"}, Port: "8123", Note: "Vowtro waits until the table's files are written again without the person. A column the table is sorted by cannot be emptied, only its row deleted.",
		open: overWeb(&clickhouseDialect, func(w *web) error { w.basic(); return nil }, runClickHouse)},
	{ID: "bigquery", Name: "Google BigQuery", Group: groupWarehouse, Form: "tables", Address: "bigquery://key:service-account-key-in-base64@project/dataset",
		Schemes: []string{"bigquery"}, Port: "443", cloud: true, Note: "Google keeps deleted rows for up to 14 more days, unless the dataset's time travel is made shorter. " + noTransactions, open: openBigQuery},
	{ID: "snowflake", Name: "Snowflake", Group: groupWarehouse, Form: "tables", Address: "snowflake://user:token@account.snowflakecomputing.com/DATABASE/SCHEMA?warehouse=NAME",
		Schemes: []string{"snowflake"}, Port: "443", cloud: true, Untried: true, Note: "Time Travel and Fail-safe keep deleted rows for some more days. " + noTransactions, open: openSnowflake},
	{ID: "databricks", Name: "Databricks SQL", Group: groupWarehouse, Form: "tables", Address: "databricks://token:access-token@workspace.cloud.databricks.com/catalog/schema?warehouse=ID",
		Schemes: []string{"databricks"}, Port: "443", cloud: true, Untried: true, Words: "delta lake", Note: "Old files stay until VACUUM runs. " + noTransactions, open: openDatabricks},
	{ID: "redshift", Name: "Amazon Redshift", Group: groupWarehouse, Form: "tables", Address: "redshift://user:password@host:5439/shop?tls=true",
		Schemes: []string{"redshift"}, Port: "5439", Untried: true, open: openPostgresLike(&redshiftDialect)},
	{ID: "trino", Name: "Trino", Group: groupWarehouse, Form: "tables", Address: "trino://user:password@host:8443/catalog/schema?tls=true",
		Schemes: []string{"trino"}, Port: "8080", Words: "presto starburst", Note: "Whether rows can change depends on the database behind the catalog. " + noTransactions, open: openTrino},
	{ID: "prestodb", Name: "Presto", Group: groupWarehouse, Form: "tables", Address: "presto://user:password@host:8443/catalog/schema?tls=true",
		Schemes: []string{"presto"}, Port: "8080", Untried: true, Note: "Whether rows can change depends on the database behind the catalog. " + noTransactions, open: openTrino},
	likeMySQL("doris", "Apache Doris", "9030", groupWarehouse, "Emptying columns needs a table with a unique key. "+noTransactions, false),
	likeMySQL("starrocks", "StarRocks", "9030", groupWarehouse, "Emptying columns needs a table with a primary key. "+noTransactions, false),
	{ID: "databend", Name: "Databend", Group: groupWarehouse, Form: "tables", Address: "databend://user:password@host:443/shop?tls=true",
		Schemes: []string{"databend"}, Port: "8000", Note: noTransactions, open: overWeb(&databendDialect, func(w *web) error { w.basic(); return nil }, runDatabend)},
	{ID: "questdb", Name: "QuestDB", Group: groupSeries, Form: "tables", Address: "questdb://user:password@host:8812/qdb?tls=true",
		Schemes: []string{"questdb"}, Port: "8812", open: openPostgresLike(&questdbDialect), Note: "Rows cannot be deleted one by one, so keep them and empty the columns that name the person."},
}

var otherKinds = []Kind{
	{ID: "http", Name: "A tool with a web API", Group: groupOther, Form: "http", Words: "rest saas crm hubspot mailchimp zoho freshdesk intercom salesforce", make: func(raw json.RawMessage, opts Options, _ Kind) (Connector, error) {
		return newHTTP(raw, opts.Identity, network{allowPrivate: opts.AllowPrivateNetworks})
	}},
	{ID: "webhook", Name: "Your own code", Group: groupOther, Form: "webhook", Words: "webhook service sqs lambda", make: func(raw json.RawMessage, opts Options, _ Kind) (Connector, error) {
		return newWebhook(raw, opts.Identity, network{allowPrivate: opts.AllowPrivateNetworks})
	}},
	{ID: "manual", Name: "A person does it", Group: groupOther, Form: "manual", Words: "manual spreadsheet paper"},
}

var documentKinds = []Kind{
	{ID: "mongodb", Name: "MongoDB", Group: groupDocuments, Form: "tables", Address: "mongodb+srv://user:password@cluster.example.net/shop",
		Schemes: []string{"mongodb", "mongodb+srv"}, Port: "27017", Words: "atlas documentdb cosmos ferretdb", Note: "Fields inside others are written with dots, such as contact.email.", make: newMongo},
	{ID: "elasticsearch", Name: "Elasticsearch", Group: groupDocuments, Form: "tables", Address: "elasticsearch://user:password@host:9200?tls=true", Schemes: []string{"elasticsearch", "elastic"}, Port: "9200",
		Words: "elk lucene", Note: "For an API key, write apikey in place of the user. " + noTransactions, open: onShelf("_id", nil, openElastic)},
	{ID: "opensearch", Name: "OpenSearch", Group: groupDocuments, Form: "tables", Address: "opensearch://user:password@host:9200?tls=true", Schemes: []string{"opensearch"}, Port: "9200",
		Words: "aws", Note: noTransactions, open: onShelf("_id", nil, openElastic)},
	{ID: "easysearch", Name: "Easysearch", Group: groupDocuments, Form: "tables", Address: "easysearch://user:password@host:9200?tls=true", Schemes: []string{"easysearch"}, Port: "9200",
		Untried: true, Note: noTransactions, open: onShelf("_id", nil, openElastic)},
	{ID: "dynamodb", Name: "Amazon DynamoDB", Group: groupDocuments, Form: "tables", Address: "dynamodb://ACCESS_KEY:SECRET@dynamodb.ap-south-1.amazonaws.com?tls=true", Schemes: []string{"dynamodb"}, Port: "443",
		Words: "aws nosql", Note: readsAll + " Amazon charges for that.", open: onShelf("", nil, openDynamo, "region")},
	{ID: "cassandra", Name: "Apache Cassandra", Group: groupDocuments, Form: "tables", Address: "cassandra://user:password@host:9042/shop?tls=true", Schemes: []string{"cassandra"}, Port: "9042",
		Words: "astra keyspaces", Note: readsAll + " Cassandra keeps deleted rows on disk until its own clean-up, usually ten days later.", open: openCassandra},
	{ID: "scylladb", Name: "ScyllaDB", Group: groupDocuments, Form: "tables", Address: "scylladb://user:password@host:9042/shop?tls=true", Schemes: []string{"scylladb", "scylla"}, Port: "9042",
		Note: readsAll, open: openCassandra},
	{ID: "couchdb", Name: "Apache CouchDB", Group: groupDocuments, Form: "tables", Address: "couchdb://user:password@host:5984?tls=true", Schemes: []string{"couchdb"}, Port: "5984",
		Words: "cloudant", Note: "Each CouchDB database counts as a table. Old versions of a document stay on disk until CouchDB compacts the database.", open: onShelf("_id", []string{"_rev"}, openCouch)},
	{ID: "neo4j", Name: "Neo4j", Group: groupDocuments, Form: "tables", Address: "neo4j://user:password@host:7473/neo4j?tls=true", Schemes: []string{"neo4j"}, Port: "7474",
		Words: "graph aura", Note: "Uses the HTTP port. A label counts as a table. Deleting a node also deletes its relationships.", open: onShelf(neo4jID, nil, openNeo4j)},
	{ID: "hbase", Name: "Apache HBase", Group: groupDocuments, Form: "tables", Address: "hbase://user:password@host:8080?tls=true", Schemes: []string{"hbase"}, Port: "8080",
		Words: "hadoop", Note: "Uses HBase's REST server. " + readsAll + " Deleted cells leave the disk at the next major compaction.", open: onShelf("row", nil, openHBase)},
	{ID: "solr", Name: "Apache Solr", Group: groupDocuments, Form: "tables", Address: "solr://user:password@host:8983?tls=true", Schemes: []string{"solr"}, Port: "8983",
		Words: "lucene", Note: "Every field has to be stored, because Solr writes the whole document again.", open: onShelf("", nil, openSolr)},
	{ID: "meilisearch", Name: "Meilisearch", Group: groupDocuments, Form: "tables", Address: "meilisearch://:key@host:7700?tls=true", Schemes: []string{"meilisearch"}, Port: "7700",
		Note: readsAll, open: onShelf("", nil, openMeili)},
	{ID: "qdrant", Name: "Qdrant", Group: groupDocuments, Form: "tables", Address: "qdrant://:key@host:6333?tls=true", Schemes: []string{"qdrant"}, Port: "6333", Words: "vector ai embeddings",
		Note: vectors, open: onShelf("id", nil, openQdrant)},
	{ID: "weaviate", Name: "Weaviate", Group: groupDocuments, Form: "tables", Address: "weaviate://:key@host:8080?tls=true", Schemes: []string{"weaviate"}, Port: "8080", Words: "vector ai embeddings",
		Note: vectors, open: onShelf("id", nil, openWeaviate)},
	{ID: "chroma", Name: "Chroma", Group: groupDocuments, Form: "tables", Address: "chroma://:key@host:8000?tls=true", Schemes: []string{"chroma", "chromadb"}, Port: "8000", Words: "vector ai embeddings",
		Note: vectors, open: onShelf("id", nil, openChroma)},
	{ID: "milvus", Name: "Milvus", Group: groupDocuments, Form: "tables", Address: "milvus://user:password@host:19530/default?tls=true", Schemes: []string{"milvus"}, Port: "19530", Words: "vector ai embeddings zilliz",
		Note: vectors, open: onShelf("", nil, openMilvus)},
}

const (
	readsAll = "Vowtro reads the whole table to find a person, so a very large one takes a while."
	vectors  = "Delete records instead of emptying their fields: a vector made from someone's words can give them away again. " + readsAll
)

const emails = " An email address in a key has to be in small letters."

func keyKind(id, name, port, address, words, note string, open func(network, Kind, string) (drawerOpener, error), lists, stars bool, schemes ...string) Kind {
	return Kind{ID: id, Name: name, Group: groupKeys, Form: "keys", Address: address, Schemes: append([]string{id}, schemes...), Port: port, Words: words,
		Note: note, Lists: lists, make: makeKeys(open, lists, stars)}
}

var keyKinds = []Kind{
	keyKind("redis", "Redis", "6379", "redis://user:password@host:6379/0?tls=true", "cache session elasticache upstash memorydb keydb",
		"For a cluster, add cluster=true to the address."+emails, openRedis, true, true),
	keyKind("valkey", "Valkey", "6379", "valkey://user:password@host:6379/0?tls=true", "cache session redis elasticache",
		"For a cluster, add cluster=true to the address."+emails, openRedis, true, true, "redis"),
	keyKind("dragonfly", "Dragonfly", "6379", "dragonfly://user:password@host:6379/0?tls=true", "cache session redis", emails[1:], openRedis, true, true, "redis"),
	keyKind("memcached", "Memcached", "11211", "memcached://host:11211", "cache session elasticache",
		"Memcached cannot search, so keys are written in full. Put each server of a group on the map."+emails, openMemcached, false, false),
	keyKind("etcd", "etcd", "2379", "etcd://user:password@host:2379?tls=true", "kubernetes config",
		"Old versions of a key stay until etcd compacts its history."+emails, drawerOver(openEtcd), false, true),
	keyKind("consul", "Consul", "8500", "consul://:token@host:8501?tls=true", "hashicorp config", emails[1:], drawerOver(openConsul, "dc", "ns", "partition"), false, true),
	keyKind("zookeeper", "Apache ZooKeeper", "2181", "zookeeper://user:password@host:2181?tls=true", "kafka hadoop config",
		"A key is a path. Name what is below it and the path itself: /users/{id}/* and /users/{id}."+emails, openZooKeeper, false, true, "zk"),
	keyKind("nacos", "Nacos", "8848", "nacos://user:password@host:8848?group=DEFAULT_GROUP&tls=true", "alibaba config",
		"For version 3 and newer. Nacos keeps a history of its settings for 30 days."+emails, drawerOver(openNacos, "group", "namespace"), false, true),
}

func inSeries(k Kind) Kind {
	k.Group = groupSeries
	return k
}

func seriesKind(id, name, port, address, words, note string, open func(*web) (ledger, error), allowed ...string) Kind {
	return Kind{ID: id, Name: name, Group: groupSeries, Form: "series", Address: address, Schemes: []string{id}, Port: port, Words: words, Note: note, make: makeSeries(open, allowed...)}
}

var seriesKinds = []Kind{
	seriesKind("influxdb", "InfluxDB 2", "8086", "influxdb://:token@host:8086/bucket?org=name&tls=true", "influx metrics iot", "The label has to be a tag.", openInflux, "org"),
	seriesKind("influxdb3", "InfluxDB 3", "8181", "influxdb3://:token@host:8181/shop?tls=true", "influx metrics iot",
		"Vowtro finds and copies the person's rows. InfluxDB 3 Core cannot delete single rows, so a person decides what to do with them.", openInflux3),
	seriesKind("victoriametrics", "VictoriaMetrics", "8428", "victoriametrics://user:password@host:8428?tls=true", "metrics prometheus",
		"Deleted series leave the disk at the next merge.", openMetrics(false)),
	seriesKind("prometheus", "Prometheus", "9090", "prometheus://user:password@host:9090?tls=true", "metrics", "Prometheus has to run with its admin API switched on. It names the empty series for some more hours, until it next tidies its files.", openMetrics(true)),
	seriesKind("tdengine", "TDengine", "6041", "tdengine://user:password@host:6041/shop?tls=true", "taos iot",
		"Name the supertable. The tables under it that belong to the person go as a whole.", openTDengine),
	seriesKind("cnosdb", "CnosDB", "8902", "cnosdb://user:password@host:8902/shop?tls=true", "iot", "The label has to be a tag.", openCnos),
	inSeries(keyKind("iotdb", "Apache IoTDB", "18080", "iotdb://user:password@host:18080?tls=true", "iot sensors",
		"Uses IoTDB's REST service. A key is a path, such as root.shop.{id}.**, and its whole series goes.", drawerOver(openIoTDB), false, true)),
}

const asked = "Vowtro sends a signed message, and the step waits until your service or a person confirms it."

func messageKind(id, name, port, address, words, note string, open func(network, Kind, string) (postOffice, error), schemes ...string) Kind {
	return Kind{ID: id, Name: name, Group: groupMessages, Form: "topics", Address: address, Schemes: append([]string{id}, schemes...), Port: port, Words: words,
		Note: strings.TrimSpace(asked + " " + note), Keyed: id == "kafka", make: makeTopics(open, id == "kafka")}
}

// inCloud is for services that are always encrypted. Those that could not be tried say so.
func inCloud(k Kind, untried bool) Kind {
	k.cloud, k.Untried = true, untried
	return k
}

var messageKinds = []Kind{
	messageKind("kafka", "Apache Kafka", "9092", "kafka://user:password@host:9093?tls=true&sasl=scram-sha-512", "redpanda confluent msk event hubs aiven warpstream stream",
		"In a compacted topic Vowtro can also remove the person itself.", openKafka, "redpanda"),
	messageKind("rabbitmq", "RabbitMQ", "5672", "amqp://user:password@host:5671/?tls=true", "amqp cloudamqp amazon mq lavinmq", "Name a queue, or exchange/routing-key.", openRabbit, "amqp"),
	messageKind("pulsar", "Apache Pulsar", "8080", "pulsar://:token@host:8443?tls=true", "streamnative stream", "Uses the HTTP port. Name a topic as tenant/namespace/topic.", postOver(openPulsar)),
	messageKind("rocketmq", "Apache RocketMQ", "9876", "rocketmq://key:secret@host:9876", "alibaba stream", "Give the address of the name server.", openRocket),
	messageKind("nats", "NATS JetStream", "4222", "nats://user:password@host:4222?tls=true", "synadia stream", "", openNATS),
	messageKind("mqtt", "MQTT", "1883", "mqtt://user:password@host:8883?tls=true", "mosquitto emqx hivemq activemq artemis iot",
		"The reader needs a lasting session, or it misses what is sent while it is away.", openMQTT),
	messageKind("redis-streams", "Redis Streams", "6379", "redis://user:password@host:6379/0?tls=true", "valkey dragonfly queue bullmq", "", openRedisStream, "redis", "valkey"),
	messageKind("sqs", "Amazon SQS", "443", "sqs://ACCESS_KEY:SECRET@sqs.ap-south-1.amazonaws.com?tls=true", "aws queue", "", postOver(amazonPost("sqs", func(w *web) postman { return &sqs{w} }), "region")),
	inCloud(messageKind("sns", "Amazon SNS", "443", "sns://ACCESS_KEY:SECRET@sns.ap-south-1.amazonaws.com", "aws topic", "Name the topic by its ARN.",
		postOver(amazonPost("sns", func(w *web) postman { return &sns{w} }), "region")), true),
	inCloud(messageKind("kinesis", "Amazon Kinesis", "443", "kinesis://ACCESS_KEY:SECRET@kinesis.ap-south-1.amazonaws.com", "aws stream", "",
		postOver(amazonPost("kinesis", func(w *web) postman { return &kinesis{w} }), "region")), true),
	inCloud(messageKind("eventbridge", "Amazon EventBridge", "443", "eventbridge://ACCESS_KEY:SECRET@events.ap-south-1.amazonaws.com", "aws events bus", "",
		postOver(amazonPost("events", func(w *web) postman { return &eventBridge{w} }), "region")), true),
	inCloud(messageKind("pubsub", "Google Cloud Pub/Sub", "443", "pubsub://key:service-account-key-in-base64@project", "gcp topic", "", openPubSub), true),
	inCloud(messageKind("servicebus", "Azure Service Bus", "443", "servicebus://policy:key@name.servicebus.windows.net", "microsoft queue topic", "",
		postOver(func(_ context.Context, w *web) (postman, error) { return &serviceBus{w}, nil })), true),
}

const viaBridge = "Vowtro reaches it through its bridge, with the maker's own JDBC driver."

func bridgeKind(id, name, port, address, pattern, group, words, note string, tried bool, schemes ...string) Kind {
	return Kind{ID: id, Name: name, Group: group, Form: "tables", Address: address, Schemes: append([]string{id}, schemes...), Port: port, Words: strings.TrimSpace(words + " jdbc"),
		Note: strings.TrimSpace(viaBridge + " " + note), Untried: !tried, Bridge: true, open: overBridge(pattern)}
}

const (
	onlyACID   = "Rows can only change in tables that Hive keeps as transactional."
	bridgeFile = "Put the file into the bridge's data folder. Nothing else should write to it at the same time."
)

var bridgeKinds = []Kind{
	bridgeKind("db2", "IBM Db2", "50000", "db2://user:password@host:50000/SHOP", "jdbc:db2://{host}/{path}", groupSQL, "ibm", "", false),
	bridgeKind("informix", "IBM Informix", "9088", "informix://user:password@host:9088/shop?server=name", "jdbc:informix-sqli://{host}/{path}:INFORMIXSERVER={server}", groupSQL, "ibm", "", false),
	bridgeKind("saphana", "SAP HANA", "30015", "saphana://user:password@host:30015/HDB", "jdbc:sap://{host}/?databaseName={path}", groupSQL, "sap", "", false, "hana"),
	bridgeKind("firebird", "Firebird", "3050", "firebird://user:password@host:3050/shop", "jdbc:firebirdsql://{host}/{file}", groupSQL, "interbase", "Name the database by its alias, or by its whole path on the server.", true),
	bridgeKind("iris", "InterSystems IRIS", "1972", "iris://user:password@host:1972/USER?schema=SQLUser", "jdbc:IRIS://{host}/{path}", groupSQL, "cache healthcare", "", true),
	bridgeKind("ignite", "Apache Ignite", "10800", "ignite://user:password@host:10800/PUBLIC", "jdbc:ignite:thin://{host}/{path}", groupSQL, "gridgain", "", true),
	bridgeKind("oceanbase-oracle", "OceanBase, Oracle mode", "2881", "oceanbase-oracle://user:password@host:2881/SHOP", "jdbc:oceanbase://{host}/{path}", groupSQL, "", "", false),
	bridgeKind("h2", "H2", "9092", "h2://user:password@host:9092/shop", "jdbc:h2:tcp://{host}/{path}", groupSQL, "java", "", true),
	bridgeKind("sqlite", "SQLite files", "", "sqlite://bridge/shop.db", "jdbc:sqlite:/data/{path}", groupSQL, "", bridgeFile, true),
	bridgeKind("duckdb", "DuckDB files", "", "duckdb://bridge/shop.duckdb", "jdbc:duckdb:/data/{path}", groupWarehouse, "", bridgeFile, true),
	bridgeKind("access", "Microsoft Access files", "", "access://bridge/shop.accdb", "jdbc:ucanaccess:///data/{path}", groupSQL, "mdb accdb office", bridgeFile, true),
	bridgeKind("dameng", "Dameng DM8", "5236", "dameng://user:password@host:5236/SHOP", "jdbc:dm://{host}/{path}", groupSQL, "dm", "", false),
	bridgeKind("yashandb", "YashanDB", "1688", "yashandb://user:password@host:1688/shop", "jdbc:yasdb://{host}/{path}", groupSQL, "", "", false),
	bridgeKind("xugu", "XuguDB", "5138", "xugu://user:password@host:5138/shop", "jdbc:xugu://{host}/{path}", groupSQL, "", "", false),
	bridgeKind("oscar", "Oscar (ShenTong)", "2003", "oscar://user:password@host:2003/shop", "jdbc:oscar://{host}/{path}", groupSQL, "shentong", "", false),
	bridgeKind("sundb", "SUNDB", "22581", "sundb://user:password@host:22581/shop", "jdbc:sundb://{host}/{path}", groupSQL, "", "", false),
	bridgeKind("gbase8s", "GBase 8s", "9088", "gbase8s://user:password@host:9088/shop?server=name", "jdbc:gbasedbt-sqli://{host}/{path}:GBASEDBTSERVER={server}", groupSQL, "", "", false),
	bridgeKind("gbase8a", "GBase 8a", "5258", "gbase8a://user:password@host:5258/shop", "jdbc:gbase://{host}/{path}", groupWarehouse, "", "", false),
	bridgeKind("teradata", "Teradata", "1025", "teradata://user:password@host:1025/shop", "jdbc:teradata://{name}/DATABASE={path},DBS_PORT={port}", groupWarehouse, "vantage", "", false),
	bridgeKind("vertica", "Vertica", "5433", "vertica://user:password@host:5433/shop", "jdbc:vertica://{host}/{path}", groupWarehouse, "", "", false),
	bridgeKind("exasol", "Exasol", "8563", "exasol://user:password@host:8563?schema=SHOP", "jdbc:exa:{host}", groupWarehouse, "", "", false),
	bridgeKind("hive", "Apache Hive", "10000", "hive://user:password@host:10000/shop", "jdbc:hive2://{host}/{path}", groupWarehouse, "hadoop argo", onlyACID, false),
	bridgeKind("spark", "Apache Spark SQL", "10000", "spark://user:password@host:10000/shop", "jdbc:hive2://{host}/{path}", groupWarehouse, "thrift delta", "Rows can only change in tables that allow it, such as Delta or Iceberg.", false),
	bridgeKind("kyuubi", "Apache Kyuubi", "10009", "kyuubi://user:password@host:10009/shop", "jdbc:kyuubi://{host}/{path}", groupWarehouse, "spark", "Rows can only change in tables that allow it, such as Delta or Iceberg.", false),
	bridgeKind("impala", "Apache Impala", "21050", "impala://user:password@host:21050/shop", "jdbc:impala://{host}/{path}", groupWarehouse, "cloudera kudu", "Rows can only change in Kudu tables.", false),
	bridgeKind("transwarp", "Transwarp Inceptor and ArgoDB", "10000", "transwarp://user:password@host:10000/shop", "jdbc:transwarp2://{host}/{path}", groupWarehouse, "argo inceptor", "Rows can only change in tables that are kept as transactional.", false, "argo"),
	bridgeKind("kylin", "Apache Kylin", "7070", "kylin://user:password@host:7070/project", "jdbc:kylin://{host}/{path}", groupWarehouse, "olap", "Vowtro finds and copies the person's rows. Kylin only reads, so delete them in the tables it is built from and refresh it.", false),
	bridgeKind("jdbc", "Any other database with a JDBC driver", "", "jdbc://user:password@name", "", groupOther, "java odbc",
		"Write the driver's address under a name into the bridge's list. This is also the way to connect with encryption or other options.", true),
}
