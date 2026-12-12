# Testing

Assert inlined HTML emails, queued mailables, and plain-text preservation with `go.laravel.com/mailtest` and standalone service constructors.

## Testing with `laraveltest.New` and `mailtest.New`

`laravelmailcssinliner.PendingMailer` preserves `email.Mailable` and delivers through Laravel's active mailer, so `mailtest.New(client)` works directly with typed mailable assertions:

```go
func TestOrderShippedInlinesCSS(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV":     "testing",
			"APP_KEY":     "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"MAIL_MAILER": "log",
		}),
		Packages: []laravel.Package{
			laravelmailcssinliner.New(func(cfg *laravelmailcssinliner.Config) {
				cfg.CSS = []string{".cta { background-color: #1d4ed8; color: #ffffff; }"}
			}),
		},
	})
	sent := mailtest.New(client)

	err := laravelmailcssinliner.To(testRecipient).Send(client.Context(), mail.Message{
		Subject: "Welcome",
		HTML:    `<!DOCTYPE html><html><head><style>h1 { color: #111111; }</style></head><body><h1>Hello</h1><a class="cta">Go</a></body></html>`,
		Text:    "Hello",
	})
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}

	sent.AssertSent(func(_ mail.Message, email *mail.Email) bool {
		return strings.Contains(email.HTML, "color: #111111") &&
			strings.Contains(email.HTML, "background-color: #1d4ed8") &&
			email.Text == "Hello"
	})
}
```

## Asserting queued emails

Calling `.Queue(ctx, mailable)` renders and inlines CSS before calling `Mailer.QueueEmail`, so `sent.AssertQueued` sees the final inlined HTML alongside queue metadata (`Queue`, `Connection`, `Delay`):

```go
err := laravelmailcssinliner.To(testRecipient).
	OnQueue("emails").
	Queue(client.Context(), OrderShipped{OrderID: 99})
if err != nil {
	t.Fatalf("Queue failed: %v", err)
}

sent.AssertQueued(func(m OrderShipped, q mail.QueuedEmail) bool {
	return m.OrderID == 99 &&
		q.Queue == "emails" &&
		strings.Contains(q.HTML, "color: #2563eb")
})
```

## Unit testing without booting an application

Use `mailcssinliner.New(...)` or `laravelmailcssinliner.NewService(...)` in fast unit tests that do not need a full `laravel.App`:

```go
cfg := laravelmailcssinliner.DefaultConfig()
cfg.CSS = []string{"p { color: #333333; }"}
svc, err := laravelmailcssinliner.NewService(cfg)
if err != nil {
	t.Fatalf("NewService: %v", err)
}
defer func() { _ = svc.Close() }()

out, err := svc.InlineHTML("<html><body><p>Hello</p></body></html>")
if err != nil {
	t.Fatalf("InlineHTML: %v", err)
}
if !strings.Contains(out, "color: #333333") {
	t.Fatalf("expected inlined color, got: %s", out)
}
```

Always call `Close()` (or register `t.Cleanup`) when your test configures `AllowedLinkDirs` so directory handles are released before `t.TempDir()` cleanup runs.
