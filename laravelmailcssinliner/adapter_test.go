package laravelmailcssinliner_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"

	"github.com/bowerbird-si/laravel-go-mail-css-inliner"
	"github.com/bowerbird-si/laravel-go-mail-css-inliner/laravelmailcssinliner"
)

type orderShippedMailable struct {
	OrderID int
}

func (m orderShippedMailable) Build(context.Context) mail.Message {
	return mail.Message{
		Subject: "Order shipped",
		View:    "mails.order-shipped",
		Data:    map[string]any{"OrderID": m.OrderID},
		Headers: map[string]string{"X-Order-ID": "42"},
		Tags:    map[string]string{"category": "shipping"},
		Options: []mail.TransportOption{customTransportOption{Topic: "orders"}},
	}
}

type customTransportOption struct {
	Topic string `json:"topic"`
}

func (customTransportOption) TransportOption() string { return "example.topic" }

func baseTestEnv() map[string]string {
	return map[string]string{
		"APP_ENV":           "testing",
		"APP_KEY":           "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
		"MAIL_MAILER":       "log",
		"MAIL_FROM_ADDRESS": "sender@example.test",
	}
}

func TestPackageBootsWithDefaultEmptyCSSFiles(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{
		Env:      config.NewEnv(baseTestEnv()),
		Packages: []laravel.Package{laravelmailcssinliner.New()},
	})

	svc := laravelmailcssinliner.From(client.Context())
	if svc == nil {
		t.Fatal("expected Service to be registered on application")
	}
	cfg := svc.Config()
	if len(cfg.CSSFiles) != 0 || len(cfg.AllowedLinkDirs) != 0 {
		t.Fatalf("expected empty default CSSFiles and AllowedLinkDirs, got %+v", cfg)
	}
	if !cfg.KeepStyleTags || cfg.KeepLinkTags || cfg.LinkPolicy != mailcssinliner.LinkPolicyReject {
		t.Fatalf("unexpected default config flags: %+v", cfg)
	}
}

func TestConfigLoadsFromEnvAndCode(t *testing.T) {
	dir := t.TempDir()
	envCSS := filepath.Join(dir, "env.css")
	codeCSS := filepath.Join(dir, "code.css")
	if err := os.WriteFile(envCSS, []byte("p { color: #111111; font-size: 14px; }"), 0o600); err != nil {
		t.Fatalf("write env.css: %v", err)
	}
	if err := os.WriteFile(codeCSS, []byte("p { color: #222222; }"), 0o600); err != nil {
		t.Fatalf("write code.css: %v", err)
	}

	envMap := baseTestEnv()
	envMap["MAIL_CSS_INLINER_CSS_FILES"] = envCSS
	envMap["MAIL_CSS_INLINER_MINIFY_CSS"] = "true"
	envMap["MAIL_CSS_INLINER_MAX_LINK_TAGS"] = "8"

	client := laraveltest.New(t, laravel.Options{
		Env: config.NewEnv(envMap),
		Packages: []laravel.Package{
			laravelmailcssinliner.New(func(cfg *laravelmailcssinliner.Config) {
				cfg.CSSFiles = append(cfg.CSSFiles, codeCSS)
			}),
		},
	})

	svc := laravelmailcssinliner.From(client.Context())
	if !svc.Config().MinifyCSS || svc.Config().MaxLinkTags != 8 {
		t.Fatalf("expected env settings applied, got %+v", svc.Config())
	}

	out, err := svc.InlineHTML("<html><body><p>Hello</p></body></html>")
	if err != nil {
		t.Fatalf("InlineHTML: %v", err)
	}
	if !strings.Contains(out, "color:#222222") || !strings.Contains(out, "font-size:14px") {
		t.Fatalf("expected code.css to override env.css with minified output: %s", out)
	}
}

func TestRegisterFailsWhenConfiguredCSSFileMissing(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "does-not-exist.css")
	_, err := laravel.New(laravel.Options{
		Env: config.NewEnv(baseTestEnv()),
		Packages: []laravel.Package{
			laravelmailcssinliner.New(func(cfg *laravelmailcssinliner.Config) {
				cfg.CSSFiles = []string{missing}
			}),
		},
	})
	if !errors.Is(err, mailcssinliner.ErrInvalidConfigPath) {
		t.Fatalf("expected ErrInvalidConfigPath on missing CSS file, got %v", err)
	}
}

func TestRegisterFailsOnInvalidSizeLimitsAndLinkPolicy(t *testing.T) {
	t.Run("zero-max-html-bytes", func(t *testing.T) {
		envMap := baseTestEnv()
		envMap["MAIL_CSS_INLINER_MAX_HTML_BYTES"] = "0"
		_, err := laravel.New(laravel.Options{
			Env:      config.NewEnv(envMap),
			Packages: []laravel.Package{laravelmailcssinliner.New()},
		})
		if !errors.Is(err, laravelmailcssinliner.ErrInvalidConfig) {
			t.Fatalf("expected ErrInvalidConfig, got %v", err)
		}
	})

	t.Run("invalid-link-policy", func(t *testing.T) {
		envMap := baseTestEnv()
		envMap["MAIL_CSS_INLINER_LINK_POLICY"] = "fetch-everything"
		_, err := laravel.New(laravel.Options{
			Env:      config.NewEnv(envMap),
			Packages: []laravel.Package{laravelmailcssinliner.New()},
		})
		if !errors.Is(err, laravelmailcssinliner.ErrInvalidConfig) {
			t.Fatalf("expected ErrInvalidConfig, got %v", err)
		}
	})
}

func TestViewMailableRenderSendAndTransportOptionsPreserved(t *testing.T) {
	views := fstest.MapFS{
		"mails/order-shipped.html": &fstest.MapFile{
			Data: []byte(`<!DOCTYPE html><html><head><style>.badge { color: #059669; }</style></head><body><span class="badge">Order #{{.OrderID}}</span></body></html>`),
		},
	}

	client := laraveltest.New(t, laravel.Options{
		Env:   config.NewEnv(baseTestEnv()),
		Views: views,
		Packages: []laravel.Package{
			laravelmailcssinliner.New(func(cfg *laravelmailcssinliner.Config) {
				cfg.CSS = []string{".badge { font-weight: bold; }"}
			}),
		},
	})
	sent := mailtest.New(client)

	err := laravelmailcssinliner.To(mail.Addr("buyer@example.test")).
		CC(mail.Addr("ops@example.test")).
		Send(client.Context(), orderShippedMailable{OrderID: 42})
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}

	sent.AssertSent(func(m orderShippedMailable, email *mail.Email) bool {
		if m.OrderID != 42 || !email.HasTo("buyer@example.test") || !email.HasCC("ops@example.test") {
			return false
		}
		if !strings.Contains(email.HTML, "color: #059669") || !strings.Contains(email.HTML, "font-weight: bold") {
			t.Errorf("expected inlined view CSS, got: %s", email.HTML)
			return false
		}
		if email.Headers["X-Order-ID"] != "42" || email.Tags["category"] != "shipping" {
			t.Errorf("expected headers and tags preserved")
			return false
		}
		opt, ok, err := email.Option[customTransportOption]()
		if err != nil || !ok || opt.Topic != "orders" {
			t.Errorf("expected transport option preserved: ok=%v opt=%+v err=%v", ok, opt, err)
			return false
		}
		return true
	})
}

func TestQueuedMailInlinedBeforeQueueing(t *testing.T) {
	views := fstest.MapFS{
		"mails/order-shipped.html": &fstest.MapFile{
			Data: []byte(`<!DOCTYPE html><html><head><style>.badge { color: #2563eb; }</style></head><body><span class="badge">Order #{{.OrderID}}</span></body></html>`),
		},
	}

	client := laraveltest.New(t, laravel.Options{
		Env:      config.NewEnv(baseTestEnv()),
		Views:    views,
		Packages: []laravel.Package{laravelmailcssinliner.New()},
	})
	sent := mailtest.New(client)

	err := laravelmailcssinliner.To(mail.Addr("buyer@example.test")).
		OnQueue("emails").
		Delay(30*time.Second).
		Queue(client.Context(), orderShippedMailable{OrderID: 99})
	if err != nil {
		t.Fatalf("Queue failed: %v", err)
	}

	sent.AssertQueued(func(m orderShippedMailable, q mail.QueuedEmail) bool {
		if m.OrderID != 99 || q.Queue != "emails" || q.Delay != 30*time.Second {
			return false
		}
		dom := inspectHTMLDOM(t, q.HTML)
		if len(dom.StyledElements) != 1 {
			t.Errorf("expected 1 styled element in queued HTML, got %d (%+v)\nhtml:\n%s", len(dom.StyledElements), dom.StyledElements, q.HTML)
			return false
		}
		return dom.StyledElements[0].Tag == "span" &&
			dom.StyledElements[0].Declarations["color"] == "#2563eb"
	})
}

func TestFromPanicsWhenPackageNotRegistered(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{
		Env: config.NewEnv(baseTestEnv()),
	})

	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic when calling Send without registering laravelmailcssinliner.New()")
		}
	}()
	_ = laravelmailcssinliner.To(mail.Addr("buyer@example.test")).Send(client.Context(), mail.Message{
		Subject: "Unregistered",
		HTML:    "<p>Hi</p>",
	})
}

type recordingTransport struct {
	emails []*mail.Email
}

func (r *recordingTransport) Send(_ context.Context, email *mail.Email) error {
	r.emails = append(r.emails, email)
	return nil
}

func TestWrapTransportInlinesRenderedEmails(t *testing.T) {
	cfg := laravelmailcssinliner.DefaultConfig()
	cfg.CSS = []string{"p { color: #7c3aed; }"}
	svc, err := laravelmailcssinliner.NewService(cfg)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer func() { _ = svc.Close() }()

	if _, err := svc.WrapTransport(nil); !errors.Is(err, laravelmailcssinliner.ErrNilTransport) {
		t.Fatalf("expected ErrNilTransport for nil transport, got %v", err)
	}

	rec := &recordingTransport{}
	wrapped, err := svc.WrapTransport(rec)
	if err != nil {
		t.Fatalf("WrapTransport: %v", err)
	}

	orig := &mail.Email{
		Subject: "Wrapped",
		HTML:    "<html><body><p>Hello</p></body></html>",
		Text:    "Hello",
	}
	if err := wrapped.Send(context.Background(), orig); err != nil {
		t.Fatalf("wrapped Send failed: %v", err)
	}
	if orig.HTML != "<html><body><p>Hello</p></body></html>" {
		t.Fatalf("WrapTransport must not mutate caller email")
	}
	if len(rec.emails) != 1 || !strings.Contains(rec.emails[0].HTML, "color: #7c3aed") {
		t.Fatalf("expected wrapped transport to receive inlined HTML: %+v", rec.emails)
	}
}

func TestInlineMessageAndNilEmailErrors(t *testing.T) {
	svc, err := laravelmailcssinliner.NewService(laravelmailcssinliner.DefaultConfig())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	if _, err := svc.InlineEmail(nil); !errors.Is(err, laravelmailcssinliner.ErrNilEmail) {
		t.Fatalf("expected ErrNilEmail, got %v", err)
	}

	msg, err := svc.InlineMessage(mail.Message{
		Subject: "Direct",
		HTML:    `<style>p { color: #111; }</style><p>Direct</p>`,
		Text:    "Direct",
	})
	if err != nil {
		t.Fatalf("InlineMessage: %v", err)
	}
	if !strings.Contains(msg.HTML, "color: #111") || msg.Text != "Direct" {
		t.Fatalf("unexpected InlineMessage output: %+v", msg)
	}
}
