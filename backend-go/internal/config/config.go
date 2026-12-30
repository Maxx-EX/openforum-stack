// Package config loads and validates the OpenForum runtime configuration.
//
// Precedence (highest first): environment variables > config.yaml > defaults.
// Every value can be overridden by an env var with the OF_ prefix, e.g.
// OF_HTTP_ADDR, OF_DB_DRIVER, OF_MODULES.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config is the root configuration object.
type Config struct {
	App      AppConfig      `mapstructure:"app"`
	HTTP     HTTPConfig     `mapstructure:"http"`
	DB       DBConfig       `mapstructure:"db"`
	Redis    RedisConfig    `mapstructure:"redis"`
	JWT      JWTConfig      `mapstructure:"jwt"`
	Storage  StorageConfig  `mapstructure:"storage"`
	Mail     MailConfig     `mapstructure:"mail"`
	SMS      SMSConfig      `mapstructure:"sms"`
	AI       AIConfig       `mapstructure:"ai"`
	OAuth    OAuthConfig    `mapstructure:"oauth"`
	Video    VideoConfig    `mapstructure:"video"`
	Security SecurityConfig `mapstructure:"security"`
	Modules  ModulesConfig  `mapstructure:"modules"`
	Payment  PaymentConfig  `mapstructure:"payment"`
}

type AppConfig struct {
	Name      string `mapstructure:"name"`
	Env       string `mapstructure:"env"` // dev | production
	BaseURL   string `mapstructure:"base_url"`
	Locale    string `mapstructure:"locale"`
	Timezone  string `mapstructure:"timezone"`
	DataDir   string `mapstructure:"data_dir"`
	Installed bool   `mapstructure:"installed"`
	Version   string `mapstructure:"version"`
	Edition   string `mapstructure:"edition"`
}

type HTTPConfig struct {
	Addr           string        `mapstructure:"addr"`
	ReadTimeout    time.Duration `mapstructure:"read_timeout"`
	WriteTimeout   time.Duration `mapstructure:"write_timeout"`
	IdleTimeout    time.Duration `mapstructure:"idle_timeout"`
	MaxBodyBytes   int64         `mapstructure:"max_body_bytes"`
	TrustedProxies []string      `mapstructure:"trusted_proxies"`
	StaticDir      string        `mapstructure:"static_dir"`
}

type DBConfig struct {
	Driver       string `mapstructure:"driver"` // postgres | sqlite
	Host         string `mapstructure:"host"`
	Port         int    `mapstructure:"port"`
	User         string `mapstructure:"user"`
	Password     string `mapstructure:"password"`
	Name         string `mapstructure:"name"`
	SSLMode      string `mapstructure:"sslmode"`
	DSN          string `mapstructure:"dsn"`
	MaxOpenConns int    `mapstructure:"max_open_conns"`
	MaxIdleConns int    `mapstructure:"max_idle_conns"`
	RLS          bool   `mapstructure:"rls"`
	AutoMigrate  bool   `mapstructure:"auto_migrate"`
}

type RedisConfig struct {
	Addr     string `mapstructure:"addr"`
	Password string `mapstructure:"password"`
	DB       int    `mapstructure:"db"`
	PoolSize int    `mapstructure:"pool_size"`
}

type JWTConfig struct {
	KeyDir        string        `mapstructure:"key_dir"`
	Issuer        string        `mapstructure:"issuer"`
	AccessTTL     time.Duration `mapstructure:"access_ttl"`
	RefreshTTL    time.Duration `mapstructure:"refresh_ttl"`
	PrivateKeyPEM string        `mapstructure:"private_key_pem"`
	PublicKeyPEM  string        `mapstructure:"public_key_pem"`
}

type StorageConfig struct {
	Driver    string `mapstructure:"driver"` // local | minio
	Dir       string `mapstructure:"dir"`
	Endpoint  string `mapstructure:"endpoint"`
	AccessKey string `mapstructure:"access_key"`
	SecretKey string `mapstructure:"secret_key"`
	Bucket    string `mapstructure:"bucket"`
	UseSSL    bool   `mapstructure:"use_ssl"`
	PublicURL string `mapstructure:"public_url"`
	MaxUpload int64  `mapstructure:"max_upload"`
}

type MailConfig struct {
	Driver   string `mapstructure:"driver"` // smtp | sendgrid | log
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	Username string `mapstructure:"username"`
	Password string `mapstructure:"password"`
	From     string `mapstructure:"from"`
	APIKey   string `mapstructure:"api_key"`
	// Encryption is ssl (implicit TLS, port 465) | starttls (587) | none.
	// Empty means "decide from the port", which keeps old configs working.
	Encryption string `mapstructure:"encryption"`
}

type SMSConfig struct {
	Driver       string            `mapstructure:"driver"` // aliyun | tencent | huawei | http | log
	AccessKey    string            `mapstructure:"access_key"`
	AccessSecret string            `mapstructure:"access_secret"`
	SignName     string            `mapstructure:"sign_name"`
	Template     string            `mapstructure:"template"`
	Endpoint     string            `mapstructure:"endpoint"`
	Extra        map[string]string `mapstructure:"extra"`
}

type AIConfig struct {
	Enabled bool          `mapstructure:"enabled"`
	BaseURL string        `mapstructure:"base_url"`
	Token   string        `mapstructure:"token"`
	Timeout time.Duration `mapstructure:"timeout"`
}

type OAuthConfig struct {
	Enabled     bool                     `mapstructure:"enabled"`
	CallbackURL string                   `mapstructure:"callback_url"`
	Providers   map[string]OAuthProvider `mapstructure:"providers"`
}

type OAuthProvider struct {
	Enabled      bool   `mapstructure:"enabled"`
	ClientID     string `mapstructure:"client_id"`
	ClientSecret string `mapstructure:"client_secret"`
	AuthURL      string `mapstructure:"auth_url"`
	TokenURL     string `mapstructure:"token_url"`
	UserInfoURL  string `mapstructure:"user_info_url"`
	Scopes       string `mapstructure:"scopes"`
	RedirectURL  string `mapstructure:"redirect_url"`
}

type VideoConfig struct {
	Enabled     bool     `mapstructure:"enabled"`
	FFmpegPath  string   `mapstructure:"ffmpeg_path"`
	FFprobePath string   `mapstructure:"ffprobe_path"`
	WorkDir     string   `mapstructure:"work_dir"`
	HLSDir      string   `mapstructure:"hls_dir"`
	Qualities   []string `mapstructure:"qualities"`
	MaxSize     int64    `mapstructure:"max_size"`
	Workers     int      `mapstructure:"workers"`
	SegmentTime int      `mapstructure:"segment_time"`
}

type SecurityConfig struct {
	Secret          string   `mapstructure:"secret"`
	AllowedOrigins  []string `mapstructure:"allowed_origins"`
	CSRFEnabled     bool     `mapstructure:"csrf_enabled"`
	RateLimitRPS    float64  `mapstructure:"rate_limit_rps"`
	RateLimitBurst  int      `mapstructure:"rate_limit_burst"`
	AdminRequire2FA bool     `mapstructure:"admin_require_2fa"`
}

type PaymentConfig struct {
	Provider            string `mapstructure:"provider"` // stripe | manual
	StripeSecret        string `mapstructure:"stripe_secret"`
	StripeWebhookSecret string `mapstructure:"stripe_webhook_secret"`
	Currency            string `mapstructure:"currency"`
}

type ModulesConfig struct {
	Enabled []string `mapstructure:"enabled"`
	Edition string   `mapstructure:"edition"`
}

// AllModules lists every switchable module key.
var AllModules = []string{
	"auth", "verification", "oauth", "profile", "follow", "forum", "comments",
	"groups", "channels", "video", "live", "ai_moderation", "recommendation", "search",
	"certification", "notifications", "points", "membership", "marketplace",
	"admin", "system", "pwa",
}

// Dependencies maps a module to the modules it requires.
var Dependencies = map[string][]string{
	"forum":          {"profile"},
	"comments":       {"forum"},
	"follow":         {"profile"},
	"groups":         {"auth", "profile"},
	"channels":       {"auth", "profile"},
	"video":          {"profile", "forum"},
	"live":           {"profile"},
	"ai_moderation":  {"forum"},
	"recommendation": {"forum", "search"},
	"search":         {"forum"},
	"certification":  {"profile"},
	"notifications":  {"auth"},
	"points":         {"auth"},
	"membership":     {"auth"},
	"marketplace":    {"admin"},
	"admin":          {"auth"},
	"system":         {"admin"},
}

// Load builds the configuration.
func Load() (*Config, error) {
	v := viper.New()
	v.SetConfigName("config")
	v.SetConfigType("yaml")
	v.AddConfigPath(".")
	v.AddConfigPath("/etc/openforum")
	v.AddConfigPath("$HOME/.openforum")
	v.SetEnvPrefix("OF")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	setDefaults(v)

	if p := os.Getenv("OF_CONFIG_FILE"); p != "" {
		v.SetConfigFile(p)
	}
	if err := v.ReadInConfig(); err != nil {
		var nf viper.ConfigFileNotFoundError
		if !errorsAs(err, &nf) {
			if _, ok := err.(*os.PathError); !ok && !strings.Contains(err.Error(), "no such file") {
				return nil, fmt.Errorf("read config: %w", err)
			}
		}
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config: %w", err)
	}
	cfg.normalize()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// errorsAs is a tiny local shim so config does not depend on errors.As details.
func errorsAs(err error, target *viper.ConfigFileNotFoundError) bool {
	if e, ok := err.(viper.ConfigFileNotFoundError); ok {
		*target = e
		return true
	}
	return false
}

func setDefaults(v *viper.Viper) {
	v.SetDefault("app.name", "OpenForum")
	v.SetDefault("app.env", "dev")
	v.SetDefault("app.base_url", "http://localhost:8080")
	v.SetDefault("app.locale", "zh-CN")
	v.SetDefault("app.timezone", "UTC")
	v.SetDefault("app.data_dir", "./data")
	v.SetDefault("app.installed", false)

	v.SetDefault("http.addr", ":8080")
	v.SetDefault("http.read_timeout", "30s")
	v.SetDefault("http.write_timeout", "60s")
	v.SetDefault("http.idle_timeout", "90s")
	v.SetDefault("http.max_body_bytes", 32<<20) // 32 MiB default for JSON
	v.SetDefault("http.static_dir", "./web")
	v.SetDefault("http.trusted_proxies", []string{"127.0.0.1"})

	v.SetDefault("db.driver", "postgres")
	v.SetDefault("db.host", "localhost")
	v.SetDefault("db.port", 5432)
	v.SetDefault("db.user", "openforum")
	v.SetDefault("db.password", "")
	v.SetDefault("db.name", "openforum")
	v.SetDefault("db.sslmode", "disable")
	v.SetDefault("db.max_open_conns", 25)
	v.SetDefault("db.max_idle_conns", 10)
	v.SetDefault("db.rls", false)
	v.SetDefault("db.auto_migrate", true)

	v.SetDefault("redis.addr", "localhost:6379")
	v.SetDefault("redis.db", 0)
	v.SetDefault("redis.pool_size", 10)

	v.SetDefault("jwt.key_dir", "./data/keys")
	v.SetDefault("jwt.issuer", "openforum")
	v.SetDefault("jwt.access_ttl", "15m")
	v.SetDefault("jwt.refresh_ttl", "168h")

	v.SetDefault("storage.driver", "local")
	v.SetDefault("storage.dir", "./data/uploads")
	v.SetDefault("storage.bucket", "openforum")
	v.SetDefault("storage.max_upload", int64(2)<<30)

	v.SetDefault("mail.driver", "log")
	v.SetDefault("mail.port", 587)
	v.SetDefault("mail.from", "OpenForum <no-reply@localhost>")

	v.SetDefault("sms.driver", "log")

	v.SetDefault("ai.enabled", true)
	v.SetDefault("ai.base_url", "http://localhost:8000")
	v.SetDefault("ai.timeout", "10s")

	v.SetDefault("oauth.enabled", false)
	v.SetDefault("oauth.callback_url", "http://localhost:8080/api/v1/oauth")

	v.SetDefault("video.enabled", false)
	v.SetDefault("video.ffmpeg_path", "ffmpeg")
	v.SetDefault("video.ffprobe_path", "ffprobe")
	v.SetDefault("video.work_dir", "./data/video-tmp")
	v.SetDefault("video.hls_dir", "./data/hls")
	v.SetDefault("video.qualities", []string{"360p", "720p", "1080p"})
	v.SetDefault("video.max_size", int64(2)<<30)
	v.SetDefault("video.workers", 2)
	v.SetDefault("video.segment_time", 6)

	v.SetDefault("app.version", "1.3.0")
	v.SetDefault("app.edition", "full")
	v.SetDefault("payment.provider", "manual")
	v.SetDefault("payment.stripe_secret", "")
	v.SetDefault("payment.stripe_webhook_secret", "")
	v.SetDefault("payment.currency", "CNY")

	v.SetDefault("security.secret", "")
	v.SetDefault("security.allowed_origins", []string{"http://localhost:5173", "http://localhost:8080"})
	v.SetDefault("security.csrf_enabled", true)
	v.SetDefault("security.rate_limit_rps", 20.0)
	v.SetDefault("security.rate_limit_burst", 60)
	v.SetDefault("security.admin_require_2fa", false)

	v.SetDefault("modules.edition", "full")
	v.SetDefault("modules.enabled", AllModules)
}

func (c *Config) normalize() {
	if c.HTTP.MaxBodyBytes <= 0 {
		c.HTTP.MaxBodyBytes = 32 << 20
	}
	if len(c.Modules.Enabled) == 0 {
		c.Modules.Enabled = append([]string{}, AllModules...)
	}
	// Normalise module names and expand dependencies so a module can never be
	// enabled without its prerequisites.
	set := map[string]bool{}
	for _, m := range c.Modules.Enabled {
		set[strings.TrimSpace(m)] = true
	}
	for changed := true; changed; {
		changed = false
		for m := range set {
			for _, dep := range Dependencies[m] {
				if !set[dep] {
					set[dep] = true
					changed = true
				}
			}
		}
	}
	c.Modules.Enabled = c.Modules.Enabled[:0]
	for _, m := range AllModules {
		if set[m] {
			c.Modules.Enabled = append(c.Modules.Enabled, m)
		}
	}
	if c.DB.Driver == "sqlite" && c.DB.DSN == "" {
		c.DB.DSN = filepath.Join(c.App.DataDir, "openforum.db")
	}
	if c.DB.Driver == "postgres" && c.DB.DSN == "" {
		c.DB.DSN = fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
			c.DB.Host, c.DB.Port, c.DB.User, c.DB.Password, c.DB.Name, c.DB.SSLMode)
	}
	if c.App.Version == "" {
		c.App.Version = "1.3.0"
	}
	if c.App.Edition == "" {
		c.App.Edition = c.Modules.Edition
	}
	if c.Payment.Currency == "" {
		c.Payment.Currency = "CNY"
	}
	if c.AI.Timeout == 0 {
		c.AI.Timeout = 10 * time.Second
	}
}

// Validate performs the checks that must fail fast at boot.
func (c *Config) Validate() error {
	if c.App.Env == "production" {
		if c.Security.Secret == "" {
			return fmt.Errorf("OF_SECURITY_SECRET is required in production")
		}
		if c.JWT.PrivateKeyPEM == "" && c.JWT.KeyDir == "" {
			return fmt.Errorf("jwt key material is required in production")
		}
		if len(c.Security.AllowedOrigins) == 0 {
			return fmt.Errorf("security.allowed_origins must not be empty in production")
		}
	}
	switch c.DB.Driver {
	case "postgres", "sqlite":
	default:
		return fmt.Errorf("unsupported db driver %q", c.DB.Driver)
	}
	if c.JWT.AccessTTL <= 0 || c.JWT.RefreshTTL <= 0 {
		return fmt.Errorf("token ttl must be positive")
	}
	return nil
}

// ModuleEnabled reports whether a module is switched on.
func (c *Config) ModuleEnabled(name string) bool {
	for _, m := range c.Modules.Enabled {
		if m == name {
			return true
		}
	}
	return false
}

// IsDev reports whether the app runs in development mode.
func (c *Config) IsDev() bool { return c.App.Env != "production" }
