// Command openforum is the operator CLI: unattended install, migrations,
// health checks and administrator recovery.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/openforum/openforum/backend-go/internal/auth"
	"github.com/openforum/openforum/backend-go/internal/config"
	"github.com/openforum/openforum/backend-go/internal/media"
	"github.com/openforum/openforum/backend-go/internal/messaging"
	"github.com/openforum/openforum/backend-go/internal/model"
	"github.com/openforum/openforum/backend-go/internal/modules"
	"github.com/openforum/openforum/backend-go/internal/security"
	"github.com/openforum/openforum/backend-go/internal/service"
	"github.com/openforum/openforum/backend-go/internal/store"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]
	var err error
	switch cmd {
	case "install":
		err = cmdInstall(args)
	case "migrate":
		err = cmdMigrate()
	case "check":
		err = cmdCheck()
	case "admin-key":
		err = cmdAdminKey(args)
	case "create-admin":
		err = cmdCreateAdmin(args)
	case "reset-password":
		err = cmdResetPassword(args)
	case "push-keys":
		err = cmdPushKeys()
	case "editions":
		err = cmdEditions(args)
	case "version", "--version", "-v":
		cfg, _ := config.Load()
		if cfg == nil {
			fmt.Println("OpenForum (config unavailable)")
			return
		}
		fmt.Printf("OpenForum %s edition=%s\n", cfg.App.Version, cfg.App.Edition)
	case "help", "--help", "-h":
		usage()
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`OpenForum CLI

Usage:
  openforum install --site-name NAME --site-url URL --admin-user U --admin-pass P [options]
  openforum migrate            apply pending schema migrations
  openforum check              verify environment requirements
  openforum create-admin --user U --password P [--email E]
  openforum reset-password --user U --password P
  openforum push-keys         generate the VAPID key pair for browser Web Push
  openforum editions [--dir D]  list and validate edition manifests
  openforum admin-key [--rotate] [--user admin] [--clear]
  openforum version

Configuration comes from flags, environment variables (OF_*) or config.yaml.
`)
}

func bootstrap() (*config.Config, *store.Store, *service.Service, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, nil, err
	}
	ctx := context.Background()
	st, err := store.Open(ctx, cfg)
	if err != nil {
		return nil, nil, nil, err
	}
	jwtSvc, err := auth.NewJWTService(cfg.JWT.Issuer, cfg.JWT.AccessTTL, cfg.JWT.RefreshTTL,
		cfg.JWT.KeyDir, cfg.JWT.PrivateKeyPEM, cfg.JWT.PublicKeyPEM)
	if err != nil {
		return nil, nil, nil, err
	}
	cipher, err := security.NewCipher(cfg.Security.Secret)
	if err != nil {
		return nil, nil, nil, err
	}
	mediaStore, err := media.New(cfg, cfg.App.BaseURL, cfg.Security.Secret)
	if err != nil {
		return nil, nil, nil, err
	}
	svc := service.New(service.Options{DB: st.DB, Cache: st.Cache, Cfg: cfg, JWT: jwtSvc,
		Cipher: cipher, San: security.NewSanitizer(), Media: mediaStore,
		Mail: messaging.NewMailer(cfg.Mail), SMS: messaging.NewSMS(cfg.SMS)})
	if err := st.Migrate(); err != nil {
		return nil, nil, nil, fmt.Errorf("migrate: %w", err)
	}
	return cfg, st, svc, nil
}

func cmdInstall(args []string) error {
	fs := flag.NewFlagSet("install", flag.ExitOnError)
	siteName := fs.String("site-name", "OpenForum", "site name")
	siteURL := fs.String("site-url", "http://localhost:8080", "public base URL")
	locale := fs.String("locale", "zh-CN", "default locale")
	edition := fs.String("edition", "full", "edition: lite|standard|pro|full|enterprise")
	adminUser := fs.String("admin-user", "", "administrator username")
	adminPass := fs.String("admin-pass", "", "administrator password")
	adminMail := fs.String("admin-email", "", "administrator email")
	demo := fs.Bool("demo", false, "seed demo content")
	editionRootFlag := fs.String("editions-dir", "editions", "directory holding edition manifests")
	_ = fs.Parse(args)

	if *adminUser == "" || *adminPass == "" {
		fs.Usage()
		return fmt.Errorf("--admin-user and --admin-pass are required")
	}
	cfg, st, svc, err := bootstrap()
	if err != nil {
		return err
	}
	defer st.Close()
	// The edition manifest decides which modules exist. Missing tree is not
	// fatal (a single binary may not ship editions/), but an unknown edition is.
	editionRoot := *editionRootFlag
	if mods, m, rerr := modules.Resolve(editionRoot, *edition, cfg.App.Edition, config.AllModules); rerr == nil {
		cfg.Modules.Enabled = mods
		fmt.Printf("Edition %s: %d modules enabled\n", m.Name(), len(mods))
	} else if !os.IsNotExist(unwrapPathErr(rerr)) {
		fmt.Fprintf(os.Stderr, "warning: edition manifest: %v (using configured modules)\n", rerr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	res, err := svc.RunInstall(ctx, service.InstallInput{
		SiteName: *siteName, SiteURL: *siteURL, Locale: *locale, Edition: *edition,
		AdminUser: *adminUser, AdminPass: *adminPass, AdminMail: *adminMail, DemoData: *demo,
	})
	if err != nil {
		return err
	}
	fmt.Printf("Installed %v\nAdmin: %v\n", res["site"], res["admin"])
	fmt.Println("Start the server with: openforum-server")
	return nil
}

func cmdMigrate() error {
	_, st, _, err := bootstrap()
	if err != nil {
		return err
	}
	defer st.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if err := st.Migrate(); err != nil {
		return err
	}
	var rows []struct {
		Version   string
		AppliedAt time.Time
		Duration  int64
	}
	if err := st.DB.WithContext(ctx).Table("schema_migrations").
		Order("version ASC").Find(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		fmt.Printf("  ✓ %-34s %s (%dms)\n", r.Version,
			r.AppliedAt.Format("2006-01-02 15:04:05"), r.Duration)
	}
	fmt.Printf("migrations up to date: %d file(s)\n", len(rows))
	return nil
}

func cmdCheck() error {
	cfg, st, svc, err := bootstrap()
	if err != nil {
		return err
	}
	defer st.Close()
	rep := svc.Health(context.Background())
	fmt.Printf("status: %s\nversion: %s\ndb: %s\nstorage: %s\ndata: %s\n",
		rep.Status, rep.Version, cfg.DB.Driver, cfg.Storage.Driver, cfg.App.DataDir)
	for name, c := range rep.Checks {
		state := "ok"
		if !c.OK {
			state = "FAIL"
		}
		fmt.Printf("  %-10s %-5s %.1fms %s\n", name, state, c.LatencyMS, c.Detail)
	}
	if rep.Status == "down" {
		return fmt.Errorf("critical dependency unavailable")
	}
	return nil
}

func cmdCreateAdmin(args []string) error {
	fs := flag.NewFlagSet("create-admin", flag.ExitOnError)
	user := fs.String("user", "", "username")
	pass := fs.String("password", "", "password")
	email := fs.String("email", "", "email")
	_ = fs.Parse(args)
	if *user == "" || *pass == "" {
		return fmt.Errorf("--user and --password are required")
	}
	if err := auth.ValidatePasswordStrength(*pass); err != nil {
		return err
	}
	_, st, _, err := bootstrap()
	if err != nil {
		return err
	}
	defer st.Close()
	hash, err := auth.HashPassword(*pass)
	if err != nil {
		return err
	}
	var existing model.User
	if err := st.DB.Where("username = ?", *user).Take(&existing).Error; err == nil {
		return fmt.Errorf("user %q already exists", *user)
	}
	var emailPtr *string
	if *email != "" {
		emailPtr = email
	}
	u := model.User{PublicID: service.NewPublicID(), Username: *user, Email: emailPtr,
		PasswordHash: hash, Role: model.RoleAdmin, Status: model.StatusNormal, Level: 10}
	if err := st.DB.Create(&u).Error; err != nil {
		return err
	}
	st.DB.Create(&model.UserProfile{UserID: u.ID, Nickname: *user})
	fmt.Println("administrator created:", *user)
	return nil
}

// cmdAdminKey reports, rotates or clears the console key. The key itself is
// only ever shown once, right when it is minted.
func cmdAdminKey(args []string) error {
	fs := flag.NewFlagSet("admin-key", flag.ExitOnError)
	rotate := fs.Bool("rotate", false, "mint a new key and print it")
	clear := fs.Bool("clear", false, "disarm the key")
	user := fs.String("user", "admin", "administrator username the key belongs to")
	_ = fs.Parse(args)
	_, st, svc, err := bootstrap()
	if err != nil {
		return err
	}
	defer st.Close()
	ctx := context.Background()
	if *clear {
		if err := svc.ClearAdminKey(ctx, 0); err != nil {
			return err
		}
		fmt.Println("console key cleared")
		return nil
	}
	if *rotate {
		key, err := svc.RotateAdminKey(ctx, 0, *user)
		if err != nil {
			return err
		}
		fmt.Println("new console key (shown once):", key)
		fmt.Println("sign in with username", *user, "and this key in the password field")
		return nil
	}
	info := svc.AdminKeyInfo(ctx)
	if !info.Configured {
		fmt.Println("no console key armed; run: openforum admin-key --rotate")
		return nil
	}
	fmt.Printf("console key armed for %s since %s\n", info.Username, info.CreatedAt)
	return nil
}

func cmdResetPassword(args []string) error {
	fs := flag.NewFlagSet("reset-password", flag.ExitOnError)
	user := fs.String("user", "", "username")
	pass := fs.String("password", "", "new password")
	_ = fs.Parse(args)
	if *user == "" || *pass == "" {
		return fmt.Errorf("--user and --password are required")
	}
	if err := auth.ValidatePasswordStrength(*pass); err != nil {
		return err
	}
	_, st, _, err := bootstrap()
	if err != nil {
		return err
	}
	defer st.Close()
	hash, err := auth.HashPassword(*pass)
	if err != nil {
		return err
	}
	res := st.DB.Model(&model.User{}).Where("username = ?", *user).Updates(map[string]interface{}{
		"password_hash": hash, "failed_logins": 0, "locked_until": nil,
	})
	if res.RowsAffected == 0 {
		return fmt.Errorf("user %q not found", *user)
	}
	st.DB.Where("user_id = (SELECT id FROM users WHERE username = ?)", *user).
		Delete(&model.UserSession{})
	fmt.Println("password reset for", *user)
	return nil
}

// cmdPushKeys generates the VAPID pair used for browser Web Push. Run it once
// after install (the wizard already does it) or to rotate keys — rotating
// invalidates existing browser subscriptions.
func cmdPushKeys() error {
	cfg, st, svc, err := bootstrap()
	if err != nil {
		return err
	}
	defer st.Close()
	_ = cfg
	ctx := context.Background()
	pub, err := svc.EnsureVAPIDKeys(ctx)
	if err != nil {
		return err
	}
	if err := svc.SetSetting(ctx, 0, "push.enabled", "true"); err != nil {
		return err
	}
	fmt.Println("VAPID public key:", pub)
	fmt.Println("Web Push enabled. Browsers may now subscribe at /api/v1/push/subscribe")
	return nil
}

// cmdEditions lists the shipped editions and validates every manifest against
// the modules this binary can serve.
func cmdEditions(args []string) error {
	fs := flag.NewFlagSet("editions", flag.ExitOnError)
	dir := fs.String("dir", "editions", "directory holding edition manifests")
	_ = fs.Parse(args)

	set, err := modules.LoadAll(*dir)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(set))
	for n := range set {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		m := set[n]
		mods := m.EnabledModules(config.AllModules)
		status := "ok"
		if err := m.Validate(config.AllModules); err != nil {
			status = "INVALID: " + err.Error()
		}
		fmt.Printf("%-11s %-34s %2d modules  cpu=%.1f mem=%dMB  %s\n",
			n, m.Metadata.DisplayName, len(mods), m.Spec.Resources.CPU, m.Spec.Resources.Memory, status)
	}
	return nil
}

func unwrapPathErr(err error) error {
	for err != nil {
		if pe, ok := err.(*os.PathError); ok {
			return pe
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return err
		}
		err = u.Unwrap()
	}
	return nil
}
