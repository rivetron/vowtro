package core

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// BannerCategory is a group of cookies a visitor can allow. The keys are fixed, because the script maps them
// to Google Consent Mode.
type BannerCategory struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Cookies are names or name patterns such as _ga*. The script removes them when permission is taken back.
	Cookies []string `json:"cookies"`
}

type Banner struct {
	Title    string `json:"title"`
	Text     string `json:"text"`
	Position string `json:"position"`
	// ButtonSide is where the small "Cookie settings" button stays after an answer: left or right.
	ButtonSide string           `json:"button_side"`
	Categories []BannerCategory `json:"categories"`
	// Sites are the origins that may show the banner, such as https://shop.example.
	Sites        []string `json:"sites"`
	AskAgainDays int      `json:"ask_again_days"`
	// Version goes up when visitors have to be asked again.
	Version int `json:"version"`
}

var bannerKeys = []string{"necessary", "preferences", "analytics", "marketing"}

// The bottom right one is called corner because it was the only corner at first, and saved banners use that name.
var bannerPositions = []string{"top-left", "top", "top-right", "left", "center", "right", "bottom-left", "bottom", "corner"}

func defaultBanner() Banner {
	words := builtInWords["en"]
	b := Banner{Title: words["cookies_title"], Text: words["cookies_text"],
		Position: "corner", ButtonSide: "left", AskAgainDays: 180, Version: 1, Sites: []string{}}
	for _, cat := range []BannerCategory{{Key: "necessary", Cookies: []string{}}, {Key: "analytics", Cookies: []string{"_ga*"}},
		{Key: "marketing", Cookies: []string{"_gcl_*", "_fbp"}}} {
		cat.Name, cat.Description = words["cookies_"+cat.Key], words["cookies_"+cat.Key+"_text"]
		b.Categories = append(b.Categories, cat)
	}
	return b
}

var cookieName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,80}\*?$`)

func (c *Core) GetBanner(ctx context.Context) (Banner, error) {
	return getSetting(ctx, c, "banner", defaultBanner())
}

type BannerInput struct {
	Banner
	// AskAgain shows the banner to people who already chose.
	AskAgain bool `json:"ask_again"`
}

func (c *Core) SetBanner(ctx context.Context, actor Actor, in BannerInput) (Banner, error) {
	b := in.Banner
	if err := required("title", b.Title, 100); err != nil {
		return b, err
	}
	if err := required("text", b.Text, 600); err != nil {
		return b, err
	}
	if !slices.Contains(bannerPositions, b.Position) {
		return b, invalid("position must be one of %s", strings.Join(bannerPositions, ", "))
	}
	// Empty leaves it where it is.
	if !slices.Contains([]string{"", "left", "right"}, b.ButtonSide) {
		return b, invalid("the cookie settings button goes left or right")
	}
	if b.AskAgainDays < 1 || b.AskAgainDays > 365 {
		return b, invalid("ask again after 1 to 365 days")
	}
	if len(b.Categories) == 0 || b.Categories[0].Key != "necessary" {
		return b, invalid("the first category must be necessary")
	}
	var keys []string
	for i, cat := range b.Categories {
		if !slices.Contains(bannerKeys, cat.Key) || slices.Contains(keys, cat.Key) {
			return b, invalid("each category must be one of necessary, preferences, analytics and marketing, once")
		}
		keys = append(keys, cat.Key)
		if err := required("each category's name", cat.Name, 60); err != nil {
			return b, err
		}
		if err := required("each category's description", cat.Description, 400); err != nil {
			return b, err
		}
		if cat.Cookies == nil {
			b.Categories[i].Cookies = []string{}
		}
		for _, name := range cat.Cookies {
			if !cookieName.MatchString(name) || len(cat.Cookies) > 100 {
				return b, invalid("write cookies as names such as _fbp, or _ga* for all that start with _ga")
			}
		}
	}
	var err error
	if b.Sites, err = origins(b.Sites); err != nil {
		return b, err
	}
	plan, err := c.GetPlan(ctx)
	if err != nil {
		return b, err
	}
	return b, c.tx(ctx, func(c *Core, tx pgx.Tx) error {
		// One at a time, so a save is always compared with the one it replaces.
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(7361004)`); err != nil {
			return err
		}
		old, err := readSetting(ctx, tx, "banner", defaultBanner())
		if err != nil {
			return err
		}
		// Sites that were allowed under an earlier plan keep working, but cannot be exchanged for others.
		added := slices.ContainsFunc(b.Sites, func(s string) bool { return !slices.Contains(old.Sites, s) })
		if n := plan.Plan.Sites; n > 0 && len(b.Sites) > n && added {
			return invalid("the %s plan covers %s; add a licence key under Settings, Plan for more", plan.Plan.Name, plural(n, "website"))
		}
		if b.ButtonSide == "" {
			b.ButtonSide = old.ButtonSide
		}
		b.Version = old.Version
		// Someone who was never asked about a category has not agreed to it.
		unasked := slices.ContainsFunc(keys, func(k string) bool {
			return !slices.ContainsFunc(old.Categories, func(o BannerCategory) bool { return o.Key == k })
		})
		if in.AskAgain || unasked {
			b.Version++
		}
		if err := putSetting(ctx, tx, "banner", b); err != nil {
			return err
		}
		// The whole text goes into the evidence, so a choice can be matched to what the visitor read.
		return c.record(ctx, tx, actor, "", "banner.changed", "Cookie banner saved", map[string]any{"banner": b})
	})
}

// hostName is strict because some of these end up in a security header.
var hostName = regexp.MustCompile(`^[a-z0-9.-]+(:[0-9]+)?$`)

func origins(sites []string) ([]string, error) {
	out := []string{}
	for _, s := range sites {
		u, err := url.Parse(strings.ToLower(strings.TrimSpace(s)))
		if err != nil || u.Scheme != "https" && u.Scheme != "http" || !hostName.MatchString(u.Host) || strings.Trim(u.Path, "/") != "" {
			return nil, invalid("write each website as https://www.example.com")
		}
		if o := u.Scheme + "://" + u.Host; !slices.Contains(out, o) {
			out = append(out, o)
		}
	}
	return out, nil
}

// PublicBanner is what the script on a customer's site needs.
type PublicBanner struct {
	Title        string           `json:"title"`
	Text         string           `json:"text"`
	Position     string           `json:"position"`
	ButtonSide   string           `json:"button_side"`
	Categories   []BannerCategory `json:"categories"`
	AskAgainDays int              `json:"ask_again_days"`
	Version      int              `json:"version"`
	Theme        Theme            `json:"theme"`
	NoticeURL    string           `json:"notice_url"`
	Mark         bool             `json:"mark"`
	Language     string           `json:"language"`
	Languages    []string         `json:"languages"`
	// Words are those around the company's own text, such as the ones on the buttons.
	Words map[string]string `json:"words"`
}

var bannerWords = []string{"notice", "language", "cookies_always", "cookies_reject", "cookies_accept", "cookies_choose", "cookies_save", "cookies_again", "cookies_signal"}

var errSite = &Error{Status: 403, Message: "add this website to the cookie banner's list in Vowtro first"}

// BannerFor returns the banner for a site. An empty origin is the Vowtro app itself, showing a preview.
func (c *Core) BannerFor(ctx context.Context, origin, language string) (PublicBanner, error) {
	var out PublicBanner
	b, err := c.GetBanner(ctx)
	if err != nil {
		return out, err
	}
	if origin != "" && origin != c.cfg.BaseURL && !slices.Contains(b.Sites, origin) {
		return out, errSite
	}
	theme, err := c.GetTheme(ctx)
	if err != nil {
		return out, err
	}
	plan, err := c.GetPlan(ctx)
	if err != nil {
		return out, err
	}
	t, err := c.texts(ctx)
	if err != nil {
		return out, err
	}
	s, offered := t.pick(language, partCookies, nil)
	notice, err := c.noticeIn(ctx, s.Language)
	if err != nil {
		return out, err
	}
	words := map[string]string{}
	for _, key := range bannerWords {
		words[key] = s.Words[key]
	}
	for i, cat := range b.Categories {
		b.Categories[i].Name, b.Categories[i].Description = s.Words["cookies_"+cat.Key], s.Words["cookies_"+cat.Key+"_text"]
	}
	// The logo is not shown in the banner, and it would be sent on every page view.
	theme.Logo = ""
	return PublicBanner{Title: s.Words["cookies_title"], Text: s.Words["cookies_text"], Position: b.Position, ButtonSide: b.ButtonSide, Categories: b.Categories, AskAgainDays: b.AskAgainDays,
		Version: b.Version, Theme: theme, NoticeURL: notice, Mark: plan.Plan.ConsentMark,
		Language: s.Language, Languages: offered, Words: words}, nil
}

type BannerChoice struct {
	Visitor string   `json:"visitor"`
	Action  string   `json:"action"`
	Allowed []string `json:"allowed"`
	Version int      `json:"version"`
	// Language is the one the visitor read.
	Language string `json:"language"`
	// Signal means that the browser asked not to sell or share data (Global Privacy Control).
	Signal bool `json:"signal"`
}

var visitorID = regexp.MustCompile(`^[0-9a-f-]{36}$`)

// SaveChoice records what a visitor chose. It holds no address, browser or page.
func (c *Core) SaveChoice(ctx context.Context, origin string, in BannerChoice) error {
	b, err := c.GetBanner(ctx)
	if err != nil {
		return err
	}
	if !slices.Contains(b.Sites, origin) {
		return errSite
	}
	if !visitorID.MatchString(in.Visitor) || !slices.Contains([]string{"accept", "reject", "choose", "signal"}, in.Action) || in.Version < 1 || in.Version > b.Version {
		return invalid("this is not a banner choice")
	}
	if !languageCode.MatchString(in.Language) {
		in.Language = ""
	}
	allowed := []string{}
	for _, cat := range b.Categories {
		if slices.Contains(in.Allowed, cat.Key) {
			allowed = append(allowed, cat.Key)
		}
	}
	_, err = c.db.Exec(ctx, `insert into banner_choices (visitor, action, allowed, version, site, language, signal) values ($1, $2, $3, $4, $5, $6, $7)`,
		in.Visitor, in.Action, allowed, in.Version, origin, in.Language, in.Signal)
	return err
}

type SavedChoice struct {
	At      time.Time `json:"at" db:"at"`
	Visitor string    `json:"visitor" db:"visitor"`
	Action  string    `json:"action" db:"action"`
	Allowed []string  `json:"allowed" db:"allowed"`
	Version int       `json:"version" db:"version"`
	Site    string    `json:"site" db:"site"`
	// Language is empty for answers from before the banner had more than one.
	Language string `json:"language" db:"language"`
	Signal   bool   `json:"signal" db:"signal"`
}

// ListChoices returns the newest choices, or those of one visitor when someone asks about theirs.
func (c *Core) ListChoices(ctx context.Context, visitor string) ([]SavedChoice, error) {
	return many[SavedChoice](ctx, c.db, `select at, visitor, action, allowed, version, site, language, signal from banner_choices
		where $1 = '' or visitor = $1 order by at desc limit 200`, strings.TrimSpace(visitor))
}

type BannerCounts struct {
	Visitors int            `json:"visitors"`
	Allowed  map[string]int `json:"allowed"`
	Rejected int            `json:"rejected"`
}

// CountChoices looks at each visitor's latest choice in the last 30 days.
func (c *Core) CountChoices(ctx context.Context) (BannerCounts, error) {
	n := BannerCounts{Allowed: map[string]int{}}
	const latest = `with latest as (select distinct on (visitor) allowed from banner_choices
		where at > now() - interval '30 days' order by visitor, at desc) `
	if err := c.db.QueryRow(ctx, latest+`select count(*), count(*) filter (where allowed <@ '{necessary}') from latest`).Scan(&n.Visitors, &n.Rejected); err != nil {
		return n, err
	}
	rows, err := many[struct {
		Key   string `db:"key"`
		Count int    `db:"count"`
	}](ctx, c.db, latest+`select a as key, count(*)::int as count from latest, unnest(allowed) a group by a`)
	for _, r := range rows {
		n.Allowed[r.Key] = r.Count
	}
	return n, err
}
