package credskeeper

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config says which Thing to sign in as and where to keep its files. An
// application fills it from its own configuration. The creds-keeper binary
// fills it with ConfigFromEnv. Zero values take the defaults New documents.
type Config struct {
	URL      string // platform base URL
	Identity string // the Thing's login email
	Password string // needed only until the first sync has saved a session

	// CredsFile is the creds file to write: the same path the program
	// connects with.
	CredsFile string
	// SessionFile defaults to platform-session.json beside CredsFile.
	SessionFile string
	// CredsMode defaults to 0600. It may never grant other users access.
	CredsMode os.FileMode
	// SyncInterval defaults to 5m.
	SyncInterval time.Duration
	// AllowInsecure lets URL be http://. Only for development: the first
	// sync sends a password and receives a private key.
	AllowInsecure bool
}

const (
	defaultMode     os.FileMode = 0o600
	defaultInterval             = 5 * time.Minute
)

// normalize checks c and fills its defaults. New and ConfigFromEnv both use
// it, so the binary and an application refuse the same things.
func (c Config) normalize() (Config, error) {
	if c.URL == "" {
		return c, errors.New("the platform URL is required")
	}
	u, err := url.Parse(c.URL)
	if err != nil || u.Host == "" {
		return c, fmt.Errorf("the platform URL %q is not a URL", c.URL)
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && c.AllowInsecure:
	default:
		return c, errors.New("the platform URL must be https://: the first sync sends a password and receives a private key (allow insecure only for development)")
	}
	if c.Identity == "" {
		return c, errors.New("the platform identity is required: the Thing's login email")
	}
	if c.CredsFile == "" {
		return c, errors.New("the creds file path is required: the file to write, the same path the program reads")
	}
	if c.SessionFile == "" {
		c.SessionFile = filepath.Join(filepath.Dir(c.CredsFile), "platform-session.json")
	}
	if c.CredsMode == 0 {
		c.CredsMode = defaultMode
	}
	if c.CredsMode > 0o777 {
		return c, fmt.Errorf("the creds file mode %o is not a permission mode", c.CredsMode)
	}
	if c.CredsMode&0o007 != 0 {
		return c, fmt.Errorf("the creds file mode %04o gives other users access; the file holds a private key", c.CredsMode)
	}
	if c.SyncInterval == 0 {
		c.SyncInterval = defaultInterval
	}
	if c.SyncInterval < 0 {
		return c, fmt.Errorf("the sync interval must be positive, got %s", c.SyncInterval)
	}

	creds, session, seed := filepath.Clean(c.CredsFile), filepath.Clean(c.SessionFile), filepath.Clean(c.seedFile())
	if session == creds {
		return c, errors.New("the session file must not be the creds file")
	}
	if seed == creds || seed == session {
		return c, fmt.Errorf("the creds file and the session file must not be %s: a device-held seed lives there", seed)
	}
	return c, nil
}

// seedFile is where a device-held NATS seed lives: beside the creds file,
// with nk's .nk extension.
func (c Config) seedFile() string {
	return strings.TrimSuffix(c.CredsFile, filepath.Ext(c.CredsFile)) + ".nk"
}

// ConfigFromEnv reads the configuration from environment variables, for the
// creds-keeper binary and for programs configured only by environment.
// getenv is os.Getenv outside tests. An application with a configuration file
// of its own fills Config from that instead (ADR 0009 §2).
func ConfigFromEnv(getenv func(string) string) (Config, error) {
	cfg := Config{
		URL:         getenv("PLATFORM_URL"),
		Identity:    getenv("PLATFORM_IDENTITY"),
		Password:    getenv("PLATFORM_PASSWORD"),
		CredsFile:   getenv("NATS_CREDS"),
		SessionFile: getenv("SESSION_FILE"),
	}
	if cfg.URL == "" {
		return cfg, errors.New("PLATFORM_URL is required")
	}
	if cfg.Identity == "" {
		return cfg, errors.New("PLATFORM_IDENTITY is required: the Thing's login email")
	}
	if cfg.CredsFile == "" {
		return cfg, errors.New("NATS_CREDS is required: the creds file to write, the same path the service reads")
	}
	if v := getenv("PLATFORM_ALLOW_INSECURE"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return cfg, fmt.Errorf("PLATFORM_ALLOW_INSECURE must be true or false, got %q", v)
		}
		cfg.AllowInsecure = b
	}
	if v := getenv("CREDS_FILE_MODE"); v != "" {
		mode, err := strconv.ParseUint(v, 8, 32)
		if err != nil {
			return cfg, fmt.Errorf("CREDS_FILE_MODE must be an octal mode such as 0600 or 0640, got %q", v)
		}
		if mode == 0 {
			return cfg, errors.New("CREDS_FILE_MODE 0 leaves the owner unable to read the file")
		}
		cfg.CredsMode = os.FileMode(mode)
	}
	if v := getenv("SYNC_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return cfg, fmt.Errorf("SYNC_INTERVAL must be a positive duration, got %q", v)
		}
		cfg.SyncInterval = d
	}
	return cfg.normalize()
}
