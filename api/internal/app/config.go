package app

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// defaultServerPort is used when PORT is not set, which is the case locally.
// Cloud Run always sets it.
const defaultServerPort = "8080"

const defaultSiteURL = "https://aocn.dev"

type Config struct {
	// Dev turns on stand-ins for local development: emails are logged instead of sent
	// when there is no Resend key, random signing keys are used when there are none, and
	// logging in on the website is off without a GitHub OAuth app.
	// Only `devbox run api` sets it. Without it, missing secrets stop the API at startup,
	// so a broken deploy cannot quietly accept signups that never send an email.
	Dev bool `yaml:"dev"`

	Server struct {
		Port string `yaml:"port"`
	} `yaml:"server"`

	Schedule struct {
		Path string `yaml:"path"`
	} `yaml:"schedule"`

	// Doors says where the challenges repository uploaded the doors: a GCS bucket on Cloud Run, a folder laid
	// out like it locally.
	Doors struct {
		Bucket string `yaml:"bucket"`
		Dir    string `yaml:"dir"`
	} `yaml:"doors"`

	Site struct {
		URL string `yaml:"url"`
	} `yaml:"site"`

	Database struct {
		URL string `yaml:"url"`
	} `yaml:"database"`

	Resend struct {
		APIKey      string `yaml:"apiKey"`
		FromAddress string `yaml:"fromAddress"`
		SegmentID   string `yaml:"segmentId"`
	} `yaml:"resend"`

	Subscribe struct {
		SigningKey string `yaml:"signingKey"`
	} `yaml:"subscribe"`

	// GitHub is the OAuth app people log in to the website with.
	GitHub struct {
		ClientID     string `yaml:"clientId"`
		ClientSecret string `yaml:"clientSecret"`
	} `yaml:"github"`

	Session struct {
		SigningKey string `yaml:"signingKey"`
	} `yaml:"session"`

	// Previewers get doors early, to test and review them: see ParsePreviewers. GitHub user
	// IDs, never logins, which can be renamed and then taken by someone else.
	Previewers string `yaml:"previewers"`

	// PreviewerAccess is Previewers, read by ParseConfig.
	PreviewerAccess Previewers `yaml:"-"`

	// Unranked are on leaderboards without a place on them: see ParseUnranked. GitHub user
	// IDs, like Previewers.
	Unranked string `yaml:"unranked"`

	// UnrankedIDs is Unranked, read by ParseConfig.
	UnrankedIDs map[int64]bool `yaml:"-"`
}

// ParseConfig reads ./config.yaml relative to the working directory, so the API must
// be started from the api/ directory. `devbox run api` does that; so does the
// container, which copies the file next to the binary.
func ParseConfig() (*Config, error) {
	data, err := os.ReadFile("./config.yaml")
	if err != nil {
		return nil, err
	}

	cfg := &Config{}
	if err := yaml.Unmarshal([]byte(os.ExpandEnv(string(data))), cfg); err != nil {
		return nil, err
	}

	if cfg.Server.Port == "" {
		cfg.Server.Port = defaultServerPort
	}
	if cfg.Site.URL == "" {
		cfg.Site.URL = defaultSiteURL
	}
	cfg.Site.URL = strings.TrimSuffix(cfg.Site.URL, "/")

	if err := cfg.validate(OnCloudRun()); err != nil {
		return nil, err
	}
	if cfg.PreviewerAccess, err = ParsePreviewers(cfg.Previewers); err != nil {
		return nil, err
	}
	if cfg.UnrankedIDs, err = ParseUnranked(cfg.Unranked); err != nil {
		return nil, err
	}

	return cfg, nil
}

// minSessionKeyBytes is the shortest session signing key accepted: 256 bits of key for
// HS256, as openssl rand -base64 32 gives (44 characters).
const minSessionKeyBytes = 32

func (c *Config) validate(onCloudRun bool) error {
	// No stand-in for the database, not even in dev mode: `devbox run api` points at the
	// local one.
	if c.Database.URL == "" {
		return errors.New("database.url is required")
	}

	switch {
	case c.Doors.Bucket != "" && c.Doors.Dir != "":
		return errors.New("doors: set bucket or dir, not both")
	case c.Doors.Bucket == "" && c.Doors.Dir == "":
		return errors.New("doors.bucket or doors.dir is required")
	case c.Doors.Dir != "" && onCloudRun:
		return errors.New("doors.dir must not be set on Cloud Run, use doors.bucket")
	}

	// The session key is all that stands between anyone with a token of their own and a
	// forged one for a previewer: HS256 with a short key can be guessed offline from a token.
	if k := c.Session.SigningKey; k != "" && len(k) < minSessionKeyBytes {
		return fmt.Errorf("session.signingKey must be at least %d characters, like openssl rand -base64 32", minSessionKeyBytes)
	}

	if c.Dev {
		if onCloudRun {
			return errors.New("dev must not be set on Cloud Run")
		}
		if c.Resend.APIKey != "" && c.Resend.SegmentID == "" {
			return errors.New("resend.segmentId is required when resend.apiKey is set")
		}
		if (c.GitHub.ClientID == "") != (c.GitHub.ClientSecret == "") {
			return errors.New("github: set clientId and clientSecret together, or neither to go without logging in")
		}
		return nil
	}

	if c.Resend.APIKey == "" || c.Resend.SegmentID == "" || c.Subscribe.SigningKey == "" {
		return errors.New("resend.apiKey, resend.segmentId and subscribe.signingKey are required; set AOCN_DEV=true for local stand-ins")
	}
	if c.GitHub.ClientID == "" || c.GitHub.ClientSecret == "" || c.Session.SigningKey == "" {
		return errors.New("github.clientId, github.clientSecret and session.signingKey are required; set AOCN_DEV=true for local stand-ins")
	}
	return nil
}

// Previewers says who may get which doors early, by GitHub user ID.
type Previewers map[int64]PreviewDoors

// PreviewDoors are the doors one previewer gets early: all of them, or some.
type PreviewDoors struct {
	All   bool
	Doors map[int]bool
}

// May reports whether the user may get the door before it opens.
func (p Previewers) May(userID int64, door int) bool {
	d, ok := p[userID]
	return ok && (d.All || d.Doors[door])
}

// ParsePreviewers reads previewers separated by spaces, each a GitHub user ID with the doors
// they get early: all of them, or a list.
//
//	9420018:all 7654321:1 1111111:3,5
//
// Anything else stops the API at startup, so a login put in by mistake, or a typo, can't
// quietly lock a previewer out.
func ParsePreviewers(s string) (Previewers, error) {
	p := Previewers{}
	for _, entry := range strings.Fields(s) {
		idText, doorsText, ok := strings.Cut(entry, ":")
		id, err := strconv.ParseInt(idText, 10, 64)
		if !ok || err != nil || id <= 0 || doorsText == "" {
			return nil, fmt.Errorf("previewers: %q must be a GitHub user ID with its doors, like 1234567:all or 1234567:1,3 (gh api users/<login> --jq .id)", entry)
		}
		if _, dup := p[id]; dup {
			return nil, fmt.Errorf("previewers: %d is listed twice; list all of their doors once, like %d:1,3", id, id)
		}
		if doorsText == "all" {
			p[id] = PreviewDoors{All: true}
			continue
		}
		doors := map[int]bool{}
		for _, d := range strings.Split(doorsText, ",") {
			door, err := strconv.Atoi(d)
			if err != nil || door < 1 {
				return nil, fmt.Errorf("previewers: %q: %q is not a door number", entry, d)
			}
			doors[door] = true
		}
		p[id] = PreviewDoors{Doors: doors}
	}
	return p, nil
}

// ParseUnranked reads GitHub user IDs separated by spaces, like "9420018 7654321". Anything
// else stops the API at startup, so a login put in by mistake can't quietly rank them anyway.
func ParseUnranked(s string) (map[int64]bool, error) {
	ids := map[int64]bool{}
	for _, text := range strings.Fields(s) {
		id, err := strconv.ParseInt(text, 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("unranked: %q must be a GitHub user ID (gh api users/<login> --jq .id)", text)
		}
		ids[id] = true
	}
	return ids, nil
}

// Doors lists every door named for a previewer, so the API can refuse doors that aren't in
// the schedule.
func (p Previewers) Doors() []int {
	var doors []int
	for _, d := range p {
		for door := range d.Doors {
			doors = append(doors, door)
		}
	}
	return doors
}

// OnCloudRun reports whether the process runs as a Cloud Run service, which always
// sets K_SERVICE.
func OnCloudRun() bool {
	return os.Getenv("K_SERVICE") != ""
}
