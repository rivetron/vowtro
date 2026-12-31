package connector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type mongodb struct {
	cfg      databaseConfig
	identity string
	net      network
}

func newMongo(raw json.RawMessage, opts Options, _ Kind) (Connector, error) {
	identity, net := opts.Identity, network{allowPrivate: opts.AllowPrivateNetworks}
	cfg, err := readDatabaseConfig(raw)
	if err != nil {
		return nil, err
	}
	if _, _, err := net.parseMongo(cfg.DSN); err != nil {
		return nil, err
	}
	if _, database := placeMongo(cfg.DSN); database == "" {
		return nil, errMongoAddress
	}
	for _, r := range append([]related{{rule: cfg.rule}}, cfg.Related...) {
		if slices.Contains(slices.Concat(r.ClearColumns, r.MaskColumns), "_id") {
			return nil, fmt.Errorf("%s._id cannot be emptied or masked, because MongoDB never changes it", r.Table)
		}
	}
	return &mongodb{cfg: cfg, identity: identity, net: net}, nil
}

var errMongoAddress = errors.New("write the address of a MongoDB database, such as mongodb://user:password@host:27017/shop")

// mongoOptions are the parts of an address that Vowtro accepts. Others could read files on this server, or sign in
// with this server's own cloud account.
var mongoOptions = []string{"authsource", "authmechanism", "tls", "ssl", "tlsinsecure", "replicaset", "directconnection", "readpreference",
	"retrywrites", "retryreads", "w", "appname", "loadbalanced"}

// mongoURL splits an address. The usual parser refuses an address with several servers in it.
var mongoURL = regexp.MustCompile(`^(?i:mongodb)(\+srv)?://(?:([^/?#]*)@)?([^/?#@]+)(?:/([^?#]*))?(?:\?([^#]*))?$`)

type mongoAddress struct {
	srv                   bool
	user, hosts, database string
	options               url.Values
}

func splitMongo(dsn string) (mongoAddress, error) {
	m := mongoURL.FindStringSubmatch(dsn)
	if m == nil {
		return mongoAddress{}, errMongoAddress
	}
	database, err := url.PathUnescape(m[4])
	if err != nil {
		return mongoAddress{}, errMongoAddress
	}
	values, err := url.ParseQuery(m[5])
	if err != nil {
		return mongoAddress{}, errMongoAddress
	}
	return mongoAddress{srv: m[1] != "", user: m[2], hosts: strings.ToLower(m[3]), database: database, options: values}, nil
}

func (a mongoAddress) option(name string) string {
	for k, v := range a.options {
		if strings.EqualFold(k, name) {
			return v[0]
		}
	}
	return ""
}

func (a mongoAddress) String() string {
	out := "mongodb"
	if a.srv {
		out += "+srv"
	}
	out += "://"
	if a.user != "" {
		out += a.user + "@"
	}
	out += a.hosts + "/" + url.PathEscape(a.database)
	if len(a.options) > 0 {
		out += "?" + a.options.Encode()
	}
	return out
}

func (n network) parseMongo(dsn string) (*options.ClientOptions, string, error) {
	a, err := splitMongo(dsn)
	if err != nil {
		return nil, "", err
	}
	for name := range a.options {
		if !slices.Contains(mongoOptions, strings.ToLower(name)) {
			return nil, "", fmt.Errorf("the connection address cannot use %q", name)
		}
	}
	if how := strings.ToUpper(a.option("authMechanism")); how != "" && how != "SCRAM-SHA-256" && how != "SCRAM-SHA-1" {
		return nil, "", errors.New("sign in to MongoDB with a user name and a password; no other authMechanism works here")
	}
	encrypted := a.srv
	for _, name := range []string{"tls", "ssl"} {
		if v := a.option(name); v != "" {
			encrypted = strings.EqualFold(v, "true")
		}
	}
	if !n.allowPrivate && !encrypted {
		return nil, "", errors.New("add tls=true to the connection address, so that it is encrypted")
	}
	return options.Client(), a.database, nil
}

// mongoWait is how long to look for a server. One of several may be down, so it is longer than one connection takes.
const mongoWait = 12 * time.Second

func (n network) mongo(ctx context.Context, dsn string) (*mongo.Client, *mongo.Database, error) {
	opts, database, err := n.parseMongo(dsn)
	if err != nil {
		return nil, nil, err
	}
	// For an address with +srv, this looks up the servers.
	opts.ApplyURI(dsn)
	if err := opts.Validate(); err != nil {
		if e := unreachable(err, "", ""); e != nil {
			return nil, nil, e
		}
		return nil, nil, errMongoAddress
	}
	opts.SetDialer(dialer(n.dial)).SetHTTPClient(n.client()).SetConnectTimeout(10 * time.Second).SetServerSelectionTimeout(mongoWait).SetTimeout(30 * time.Second)
	// This check calls an address that the other server's certificate names, past our own rules for addresses.
	opts.SetDisableOCSPEndpointCheck(true)
	opts.SetMaxPoolSize(2)
	client, err := mongo.Connect(opts)
	if err != nil {
		return nil, nil, errMongoAddress
	}
	if err := client.Ping(ctx, nil); err != nil {
		client.Disconnect(context.WithoutCancel(ctx))
		return nil, nil, plainlyMongo(err)
	}
	if database == "" {
		database = "admin"
	}
	return client, client.Database(database), nil
}

func plainlyMongo(err error) error {
	if err == nil {
		return nil
	}
	if e, ok := errors.AsType[mongo.CommandError](err); ok {
		return fmt.Errorf("the database said: %s", e.Message)
	}
	text := err.Error()
	switch {
	case strings.Contains(text, "auth error"):
		return errors.New("the database refused the user; check the name, the password and authSource")
	case strings.Contains(text, "connection refused"):
		return errors.New("nothing answers at this address")
	case strings.Contains(text, "no such host"):
		return errors.New("there is no server with this name")
	case strings.Contains(text, "is not allowed"):
		return errors.New("private addresses are not allowed on this instance")
	case strings.Contains(text, "server selection"):
		return errors.New("no server answered in time; check the address, tls and replicaSet")
	}
	return err
}

func literally(v any) bson.D { return bson.D{{Key: "$literal", Value: v}} }

func call(op string, args any) bson.D { return bson.D{{Key: op, Value: args}} }

// textOf reads any value as text. What cannot be text, such as an object, reads as nothing.
func textOf(v any) bson.D {
	return call("$convert", bson.D{{Key: "input", Value: v}, {Key: "to", Value: "string"}, {Key: "onError", Value: ""}, {Key: "onNull", Value: ""}})
}

// holds is true for documents whose field is one of the values, or whose list has one of them in it. The values are
// literals: without that, somebody who types "$email" as their address would match everyone.
func holds(field string, as func(any) bson.D, values []string) bson.D {
	path := "$" + field
	list := call("$cond", bson.A{call("$isArray", bson.A{path}), path, bson.A{path}})
	each := call("$map", bson.D{{Key: "input", Value: list}, {Key: "in", Value: as("$$this")}})
	return call("$expr", call("$gt", bson.A{call("$size", call("$setIntersection", bson.A{each, literally(values)})), 0}))
}

var objectID = regexp.MustCompile(`^[0-9a-f]{24}$`)

// theirs finds the documents that point at one of the keys. The keys are text here, whatever they are in the database,
// so holds decides. Where a key can only be a few things, MongoDB first gets those to look for, which can use an index.
func theirs(field string, keys []string) bson.D {
	exact, forms := holds(field, textOf, keys), bson.A{}
	for _, k := range keys {
		forms = append(forms, k)
		switch {
		case objectID.MatchString(k):
			id, err := bson.ObjectIDFromHex(k)
			if err != nil {
				return exact
			}
			forms = append(forms, id)
		case shortNumber.MatchString(k):
			if n, err := strconv.ParseInt(k, 10, 64); err == nil {
				forms = append(forms, n)
			}
		case !strings.Contains(k, "_"):
			return exact
		}
	}
	return append(bson.D{{Key: field, Value: call("$in", forms)}}, exact...)
}

// normal reads an identifier the way Subject.Normalize does. MongoDB lowers only the letters A to Z.
func (m *mongodb) normal(v any) bson.D {
	text := textOf(v)
	switch m.identity {
	case "email":
		return call("$toLower", call("$trim", bson.D{{Key: "input", Value: text}}))
	case "phone":
		parts := call("$regexFindAll", bson.D{{Key: "input", Value: text}, {Key: "regex", Value: "[0-9+]+"}})
		return call("$reduce", bson.D{{Key: "input", Value: parts}, {Key: "initialValue", Value: ""},
			{Key: "in", Value: call("$concat", bson.A{"$$value", "$$this.match"})}})
	}
	return call("$trim", bson.D{{Key: "input", Value: text}})
}

func (m *mongodb) who(c Call) bson.D {
	return holds(m.cfg.MatchColumn, m.normal, []string{c.Subject.Get(m.identity)})
}

// checked is how many of the newest documents Vowtro looks at to learn which fields there are.
const checked = 1000

func newest(stages ...bson.D) mongo.Pipeline {
	return append(mongo.Pipeline{call("$sort", bson.D{{Key: "_id", Value: -1}}), call("$limit", checked)}, stages...)
}

func (m *mongodb) Test(ctx context.Context) error {
	client, db, err := m.net.mongo(ctx, m.cfg.DSN)
	if err != nil {
		return err
	}
	defer client.Disconnect(context.WithoutCancel(ctx))
	names, err := db.ListCollectionNames(ctx, bson.D{})
	if err != nil {
		return plainlyMongo(err)
	}
	fields := []string{m.cfg.MatchColumn, m.cfg.KeyColumn}
	for _, f := range []string{m.cfg.StopColumn, m.cfg.IDColumn} {
		if f != "" {
			fields = append(fields, f)
		}
	}
	for i, r := range append([]related{{rule: m.cfg.rule}}, m.cfg.Related...) {
		if i > 0 {
			fields = []string{r.Column}
		}
		for _, x := range m.cfg.Related {
			if x.Via == r.Table {
				fields = append(fields, x.Key)
			}
		}
		if err := checkCollection(ctx, db, names, r.rule, append(fields, slices.Concat(r.ClearColumns, r.MaskColumns)...)); err != nil {
			return err
		}
	}
	return nil
}

// checkCollection changes nothing. MongoDB says nothing about a field that is misspelled, so Vowtro looks for one
// document that has it. An empty collection has none, and that is fine.
func checkCollection(ctx context.Context, db *mongo.Database, names []string, r rule, fields []string) error {
	if !slices.Contains(names, r.Table) {
		return fmt.Errorf("there is no collection called %s", r.Table)
	}
	coll := db.Collection(r.Table)
	group := bson.D{{Key: "_id", Value: nil}, {Key: "all", Value: call("$sum", 1)}}
	for i, f := range fields {
		has := call("$cond", bson.A{call("$in", bson.A{call("$type", "$"+f), bson.A{"missing", "undefined"}}), 0, 1})
		group = append(group, bson.E{Key: "f" + strconv.Itoa(i), Value: call("$sum", has)})
	}
	cursor, err := coll.Aggregate(ctx, newest(call("$group", group)))
	if err != nil {
		return plainlyMongo(err)
	}
	var counts []map[string]any
	if err := cursor.All(ctx, &counts); err != nil {
		return plainlyMongo(err)
	}
	if len(counts) > 0 {
		for i, f := range fields {
			if n, _ := counts[0]["f"+strconv.Itoa(i)].(int32); n == 0 {
				return fmt.Errorf("none of the newest %v documents in %s has a field called %s", counts[0]["all"], r.Table, f)
			}
		}
	}
	if r.Action == actionKeep {
		return nil
	}
	// Explaining a change needs the same rights as making it.
	nobody := call("$expr", false)
	command := bson.D{{Key: "delete", Value: r.Table}, {Key: "deletes", Value: bson.A{bson.D{{Key: "q", Value: nobody}, {Key: "limit", Value: 0}}}}}
	if r.Action != "delete" {
		command = bson.D{{Key: "update", Value: r.Table}, {Key: "updates", Value: bson.A{bson.D{{Key: "q", Value: nobody}, {Key: "u", Value: changeMongo(r)}, {Key: "multi", Value: true}}}}}
	}
	return plainlyMongo(db.RunCommand(ctx, bson.D{{Key: "explain", Value: command}, {Key: "verbosity", Value: "queryPlanner"}}).Err())
}

// changeMongo writes the update that applies a rule to documents that stay. Emptying removes the field. A list, and a
// field inside a list of objects, is changed in every entry.
func changeMongo(r rule) mongo.Pipeline {
	var out mongo.Pipeline
	if len(r.ClearColumns) > 0 {
		out = append(out, call("$unset", r.ClearColumns))
	}
	set := bson.D{}
	for _, f := range r.MaskColumns {
		kind := call("$type", "$"+f)
		// Random, so it says nothing about the person. What is not text cannot be masked, so it goes.
		masked := call("$concat", bson.A{"masked-", call("$substrCP", bson.A{call("$toString", call("$rand", bson.D{})), 2, 20}),
			call("$substrCP", bson.A{call("$toString", call("$rand", bson.D{})), 2, 20})})
		set = append(set, bson.E{Key: f, Value: call("$cond", bson.A{call("$in", bson.A{kind, bson.A{"string", "array"}}), masked, "$$REMOVE"})})
	}
	if len(set) > 0 {
		out = append(out, call("$set", set))
	}
	return out
}

func (m *mongodb) open(ctx context.Context) (*mongo.Database, func(), error) {
	client, db, err := m.net.mongo(ctx, m.cfg.DSN)
	if err != nil {
		return nil, nil, err
	}
	return db, func() { client.Disconnect(context.WithoutCancel(ctx)) }, nil
}

func (m *mongodb) count(ctx context.Context, filter bson.D) (int, error) {
	db, done, err := m.open(ctx)
	if err != nil {
		return 0, err
	}
	defer done()
	n, err := db.Collection(m.cfg.Table).CountDocuments(ctx, filter)
	return int(n), plainlyMongo(err)
}

func (m *mongodb) Find(ctx context.Context, c Call) (int, error) { return m.count(ctx, m.who(c)) }

func (m *mongodb) Stop(ctx context.Context, c Call) error {
	if m.cfg.StopColumn == "" {
		return ErrUnsupported
	}
	_, err := m.setUse(ctx, c, m.cfg.StopValue)
	return err
}

func (m *mongodb) Start(ctx context.Context, c Call) error {
	if m.cfg.StopColumn == "" || m.cfg.StartValue == "" {
		return ErrUnsupported
	}
	n, err := m.setUse(ctx, c, m.cfg.StartValue)
	if err == nil && n == 0 {
		return ErrUnknown
	}
	return err
}

// setUse keeps text as text. In a field of any other type, true, false and whole numbers are written as such.
func (m *mongodb) setUse(ctx context.Context, c Call, to string) (int64, error) {
	db, done, err := m.open(ctx)
	if err != nil {
		return 0, err
	}
	defer done()
	var plain any = to
	if n, err := strconv.ParseInt(to, 10, 64); err == nil {
		plain = n
	}
	if to == "true" || to == "false" {
		plain = to == "true"
	}
	isText := call("$eq", bson.A{call("$type", "$"+m.cfg.StopColumn), "string"})
	value := call("$cond", bson.A{isText, literally(to), literally(plain)})
	res, err := db.Collection(m.cfg.Table).UpdateMany(ctx, m.who(c), mongo.Pipeline{call("$set", bson.D{{Key: m.cfg.StopColumn, Value: value}})})
	if err != nil {
		return 0, plainlyMongo(err)
	}
	return res.MatchedCount, nil
}

func (m *mongodb) InUse(ctx context.Context, c Call) (int, error) {
	if m.cfg.StopColumn == "" {
		return 0, ErrUnsupported
	}
	stopped := holds(m.cfg.StopColumn, textOf, []string{m.cfg.StopValue})
	return m.count(ctx, call("$and", bson.A{m.who(c), call("$nor", bson.A{stopped})}))
}

// keys returns the key of each person who matches, as text. An ID and the text of that ID count as the same.
func (m *mongodb) keys(ctx context.Context, db *mongo.Database, c Call) ([]string, error) {
	cursor, err := db.Collection(m.cfg.Table).Aggregate(ctx, mongo.Pipeline{call("$match", m.who(c)),
		call("$group", bson.D{{Key: "_id", Value: textOf("$" + m.cfg.KeyColumn)}}), call("$limit", maxPeople+1)})
	if err != nil {
		return nil, plainlyMongo(err)
	}
	var rows []struct {
		Key string `bson:"_id"`
	}
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, plainlyMongo(err)
	}
	keys := []string{}
	for _, r := range rows {
		if r.Key == "" {
			return nil, fmt.Errorf("a document in %s has no %s that can be used as a key", m.cfg.Table, m.cfg.KeyColumn)
		}
		keys = append(keys, r.Key)
	}
	return keys, nil
}

// Delete changes the related collections first and the person last. Not every MongoDB has transactions, and this way
// a deletion that stops half way finds the person again and carries on.
func (m *mongodb) Delete(ctx context.Context, c Call) (int, error) {
	db, done, err := m.open(ctx)
	if err != nil {
		return 0, err
	}
	defer done()
	keys, err := m.keys(ctx, db, c)
	if err != nil || len(keys) == 0 {
		return 0, err
	}
	if len(keys) > maxPeople {
		return 0, tooMany(len(keys), "deleted")
	}
	steps, err := m.steps(ctx, db, keys)
	if err != nil {
		return 0, err
	}
	if err := m.cfg.guard(c, steps, m.counter(ctx, db)); err != nil {
		return 0, err
	}
	total := 0
	for _, r := range steps {
		if r.Action == actionKeep || len(r.keys) == 0 {
			continue
		}
		coll, theirs := db.Collection(r.Table), theirs(r.Column, r.keys)
		if r.Action == "delete" {
			res, err := coll.DeleteMany(ctx, theirs)
			if err != nil {
				return total, plainlyMongo(err)
			}
			total += int(res.DeletedCount)
			continue
		}
		res, err := coll.UpdateMany(ctx, theirs, changeMongo(r.rule))
		if err != nil {
			return total, plainlyMongo(err)
		}
		total += int(res.MatchedCount)
	}
	return total, nil
}

func (m *mongodb) steps(ctx context.Context, db *mongo.Database, person []string) ([]step, error) {
	return m.cfg.steps(person, func(from step, field string) ([]string, error) {
		return textsIn(ctx, db.Collection(from.Table), theirs(from.Column, from.keys), field, maxRecords+1)
	})
}

func (m *mongodb) counter(ctx context.Context, db *mongo.Database) func(step) (int, error) {
	return func(s step) (int, error) {
		n, err := db.Collection(s.Table).CountDocuments(ctx, theirs(s.Column, s.keys))
		return int(n), plainlyMongo(err)
	}
}

func (m *mongodb) Plan(ctx context.Context, c Call) ([]Part, error) {
	db, done, err := m.open(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	keys, err := m.keys(ctx, db, c)
	if err != nil {
		return nil, err
	}
	if len(keys) > maxPeople {
		return nil, tooMany(len(keys), "deleted")
	}
	steps, err := m.steps(ctx, db, keys)
	if err != nil {
		return nil, err
	}
	return m.cfg.parts(steps, m.counter(ctx, db))
}

// textsIn returns the different values of a field as text, without empty ones.
func textsIn(ctx context.Context, coll *mongo.Collection, filter bson.D, field string, limit int) ([]string, error) {
	cursor, err := coll.Aggregate(ctx, mongo.Pipeline{call("$match", filter),
		call("$group", bson.D{{Key: "_id", Value: textOf("$" + field)}}), call("$limit", limit)})
	if err != nil {
		return nil, plainlyMongo(err)
	}
	var rows []struct {
		Text string `bson:"_id"`
	}
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, plainlyMongo(err)
	}
	var out []string
	for _, r := range rows {
		if r.Text != "" {
			out = append(out, r.Text)
		}
	}
	return out, nil
}

func (m *mongodb) Match(ctx context.Context, key []byte, hashes [][]byte) ([]Subject, error) {
	db, done, err := m.open(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	path := "$" + m.cfg.MatchColumn
	list := call("$cond", bson.A{call("$isArray", bson.A{path}), path, bson.A{path}})
	cursor, err := db.Collection(m.cfg.Table).Aggregate(ctx, mongo.Pipeline{call("$project", bson.D{{Key: "_id", Value: 0},
		{Key: "v", Value: call("$map", bson.D{{Key: "input", Value: list}, {Key: "in", Value: textOf("$$this")}})}})})
	if err != nil {
		return nil, plainlyMongo(err)
	}
	defer cursor.Close(ctx)
	var found []Subject
	for cursor.Next(ctx) {
		var row struct {
			V []string `bson:"v"`
		}
		if err := cursor.Decode(&row); err != nil {
			return nil, err
		}
		for _, v := range row.V {
			if v != "" && contains(hashes, MatchHash(key, m.identity, v)) {
				found = append(found, SubjectFrom(m.identity, v))
			}
		}
	}
	return found, plainlyMongo(cursor.Err())
}

func (m *mongodb) OwnIDs(ctx context.Context, c Call) ([]string, error) {
	if m.cfg.IDColumn == "" || c.Subject.Get(m.identity) == "" {
		return nil, ErrUnsupported
	}
	db, done, err := m.open(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	return textsIn(ctx, db.Collection(m.cfg.Table), m.who(c), m.cfg.IDColumn, maxPeople)
}

func (m *mongodb) Read(ctx context.Context, c Call) ([]Records, error) {
	db, done, err := m.open(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	keys, err := m.keys(ctx, db, c)
	if err != nil || len(keys) == 0 {
		return nil, err
	}
	if len(keys) > maxPeople {
		return nil, tooMany(len(keys), "copied")
	}
	steps, err := m.steps(ctx, db, keys)
	if err != nil {
		return nil, err
	}
	var out copied
	for _, r := range slices.Backward(steps) {
		if len(r.keys) == 0 {
			continue
		}
		cursor, err := db.Collection(r.Table).Find(ctx, theirs(r.Column, r.keys), options.Find().SetLimit(maxRecords+1))
		if err != nil {
			return nil, plainlyMongo(err)
		}
		var rows []json.RawMessage
		for cursor.Next(ctx) {
			row, err := plainObject(cursor.Current)
			if err != nil {
				return nil, err
			}
			rows = append(rows, row)
		}
		if err := cursor.Err(); err != nil {
			return nil, plainlyMongo(err)
		}
		if err := out.add(r.Table, rows); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// plainObject writes a document the way a person would: an ID as text and a day as a day. MongoDB's own way of writing
// JSON wraps both in objects.
func plainObject(doc bson.Raw) (json.RawMessage, error) {
	elements, err := doc.Elements()
	if err != nil {
		return nil, err
	}
	out := []byte{'{'}
	for i, e := range elements {
		if i > 0 {
			out = append(out, ',')
		}
		name, err := json.Marshal(e.Key())
		if err != nil {
			return nil, err
		}
		value, err := plainValue(e.Value())
		if err != nil {
			return nil, err
		}
		out = append(append(append(out, name...), ':'), value...)
	}
	return append(out, '}'), nil
}

func plainValue(v bson.RawValue) ([]byte, error) {
	switch v.Type {
	case bson.TypeEmbeddedDocument:
		return plainObject(v.Document())
	case bson.TypeArray:
		values, err := v.Array().Values()
		if err != nil {
			return nil, err
		}
		out := []byte{'['}
		for i, x := range values {
			if i > 0 {
				out = append(out, ',')
			}
			one, err := plainValue(x)
			if err != nil {
				return nil, err
			}
			out = append(out, one...)
		}
		return append(out, ']'), nil
	case bson.TypeString:
		return json.Marshal(v.StringValue())
	case bson.TypeObjectID:
		return json.Marshal(v.ObjectID().Hex())
	case bson.TypeDateTime:
		return json.Marshal(v.Time().UTC())
	case bson.TypeDecimal128:
		return json.Marshal(v.Decimal128().String())
	case bson.TypeBoolean:
		return json.Marshal(v.Boolean())
	case bson.TypeInt32:
		return json.Marshal(v.Int32())
	case bson.TypeInt64:
		return json.Marshal(v.Int64())
	case bson.TypeDouble:
		if b, err := json.Marshal(v.Double()); err == nil {
			return b, nil
		}
	case bson.TypeNull, bson.TypeUndefined:
		return []byte("null"), nil
	case bson.TypeBinary:
		_, data := v.Binary()
		return json.Marshal(fmt.Sprintf("(%d bytes that are not text)", len(data)))
	}
	return json.Marshal(v.String())
}

func (m *mongodb) Fields(ctx context.Context) ([]Field, error) {
	columns, err := m.net.mongoColumns(ctx, m.cfg.DSN)
	if err != nil {
		return nil, err
	}
	return fieldsOf(columns, m.cfg), nil
}

func placeMongo(dsn string) (server, database string) {
	a, err := splitMongo(dsn)
	if err != nil {
		return "", ""
	}
	return a.hosts, a.database
}

func mongoWithDatabase(dsn, database string) (string, error) {
	a, err := splitMongo(dsn)
	if err != nil {
		return "", err
	}
	// Without authSource, the user is looked up in the database of the address, and that one is about to change.
	if a.user != "" && a.option("authSource") == "" {
		a.options.Set("authSource", "admin")
		if a.database != "" {
			a.options.Set("authSource", a.database)
		}
	}
	a.database = database
	return a.String(), nil
}

func (n network) mongoDatabases(ctx context.Context, dsn string) ([]string, error) {
	client, _, err := n.mongo(ctx, dsn)
	if err != nil {
		return nil, err
	}
	defer client.Disconnect(context.WithoutCancel(ctx))
	names, err := client.ListDatabaseNames(ctx, bson.D{})
	if err != nil {
		return nil, plainlyMongo(err)
	}
	names = slices.DeleteFunc(names, func(s string) bool { return s == "admin" || s == "config" || s == "local" })
	slices.Sort(names)
	return names, nil
}

const (
	maxCollections = 200
	// An object with more names than this is a list in disguise, such as prices by product.
	maxNames = 60
	maxDepth = 3
)

// mongoColumns learns the fields from the newest documents. The server works out the names and types, so no value
// leaves it.
func (n network) mongoColumns(ctx context.Context, dsn string) ([]Column, error) {
	client, db, err := n.mongo(ctx, dsn)
	if err != nil {
		return nil, err
	}
	defer client.Disconnect(context.WithoutCancel(ctx))
	names, err := db.ListCollectionNames(ctx, bson.D{{Key: "type", Value: "collection"}})
	if err != nil {
		return nil, plainlyMongo(err)
	}
	names = slices.DeleteFunc(names, func(s string) bool { return strings.HasPrefix(s, "system.") })
	slices.Sort(names)
	var out []Column
	for _, name := range names[:min(len(names), maxCollections)] {
		columns, err := namesIn(ctx, db.Collection(name), "", 1)
		if err != nil {
			return nil, plainlyMongo(err)
		}
		out = append(out, columns...)
	}
	for i := range out {
		if to := pointsTo(out[i], names); to != "" {
			out[i].To = to + "._id"
		}
	}
	return out, nil
}

// namesIn lists the fields at one place in a collection's documents, and then what is inside each of them.
func namesIn(ctx context.Context, coll *mongo.Collection, path string, depth int) ([]Column, error) {
	root, before := "$$ROOT", ""
	stages := []bson.D{}
	if path != "" {
		root, before = "$"+path, path+"."
		// Takes a list apart, and leaves a single object as it is.
		parts := strings.Split(path, ".")
		for i := range parts {
			stages = append(stages, call("$unwind", "$"+strings.Join(parts[:i+1], ".")))
		}
		stages = append(stages, call("$match", call("$expr", call("$eq", bson.A{call("$type", root), "object"}))))
	}
	stages = append(stages,
		call("$project", bson.D{{Key: "e", Value: call("$objectToArray", root)}}), call("$unwind", "$e"),
		// Names only from here on. A list counts as what its first entry is.
		call("$project", bson.D{{Key: "k", Value: "$e.k"}, {Key: "t", Value: call("$cond", bson.A{call("$isArray", bson.A{"$e.v"}),
			call("$type", call("$arrayElemAt", bson.A{"$e.v", 0})), call("$type", "$e.v")})}}),
		call("$group", bson.D{{Key: "_id", Value: "$k"}, {Key: "t", Value: call("$addToSet", "$t")}}),
		call("$sort", bson.D{{Key: "_id", Value: 1}}), call("$limit", maxNames+1))
	cursor, err := coll.Aggregate(ctx, newest(stages...))
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Name  string   `bson:"_id"`
		Types []string `bson:"t"`
	}
	if err := cursor.All(ctx, &rows); err != nil {
		return nil, err
	}
	if path != "" && len(rows) > maxNames {
		return nil, nil
	}
	var out []Column
	for _, r := range rows {
		if strings.ContainsAny(r.Name, ".$") {
			continue
		}
		if slices.Contains(r.Types, "object") && depth < maxDepth {
			inside, err := namesIn(ctx, coll, before+r.Name, depth+1)
			if err != nil {
				return nil, err
			}
			if out = append(out, inside...); len(inside) > 0 {
				continue
			}
		}
		id := path == "" && r.Name == "_id"
		out = append(out, Column{Table: coll.Name(), Name: before + r.Name, Text: slices.Contains(r.Types, "string"),
			Bool: slices.Contains(r.Types, "bool"), Required: id, Key: id})
	}
	return out, nil
}

// pointsTo guesses which collection a field such as userId belongs to. MongoDB does not keep this itself.
func pointsTo(c Column, names []string) string {
	flat := func(s string) string { return strings.ToLower(strings.NewReplacer("_", "", "-", "").Replace(s)) }
	name, ok := strings.CutSuffix(flat(c.Name), "id")
	if c.Key || !ok || name == "" || strings.Contains(name, ".") {
		return ""
	}
	for _, other := range names {
		if o := flat(other); other != c.Table && (o == name || o == name+"s" || o == name+"es") {
			return other
		}
	}
	return ""
}
