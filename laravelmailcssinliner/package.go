// Provenance: ported from src/CssInlinerPlugin.php and
// src/LaravelMailCssInlinerServiceProvider.php in
// fedeisas/laravel-mail-css-inliner 6.0.0 (MIT).

package laravelmailcssinliner

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/mail"

	"github.com/bowerbird-si/laravel-go-mail-css-inliner"
)

// ErrNilEmail reports that a nil *mail.Email was passed to [Service.InlineEmail]
// or a wrapped [Transport].
var ErrNilEmail = errors.New("laravelmailcssinliner: nil email")

// ErrNilTransport reports that a nil mail.Transport was passed to
// [Service.WrapTransport].
var ErrNilTransport = errors.New("laravelmailcssinliner: nil mail transport")

// Package installs mail CSS inlining in a Laravel for Go application.
//
// Its zero value installs default settings (empty CSS file list, remote
// stylesheet fetches disabled). Pass configure callbacks to [New] to customize
// [Config] after MAIL_CSS_INLINER_* environment variables are read.
//
// Package is safe to reuse across parallel test applications because Register
// builds isolated state per application.
//
// PHP equivalent: Fedeisas\LaravelMailCssInliner\LaravelMailCssInlinerServiceProvider.
type Package struct {
	configure []func(cfg *Config)
}

// New returns a mail CSS inliner [laravel.Package]. Each configure callback
// modifies [Config] after environment variables have been read.
func New(configure ...func(cfg *Config)) *Package {
	return &Package{configure: slices.Clone(configure)}
}

// Register loads MAIL_CSS_INLINER_* environment variables, applies configure
// callbacks, validates configuration, builds the inliner fail-fast, and
// registers [*Service] on app.
func (p *Package) Register(app *laravel.Registrar) error {
	cfg, err := ConfigFromEnv(app.Env())
	if err != nil {
		return err
	}
	for _, fn := range p.configure {
		if fn != nil {
			fn(&cfg)
		}
	}
	svc, err := NewService(cfg)
	if err != nil {
		return err
	}
	app.Services(svc)
	return nil
}

// Service holds the configured [*mailcssinliner.Inliner] for a Laravel for Go
// application. Retrieve it from any request, job, or application context with
// [From].
//
// PHP equivalent: Fedeisas\LaravelMailCssInliner\CssInlinerPlugin singleton.
type Service struct {
	cfg     Config
	inliner *mailcssinliner.Inliner
}

// NewService constructs a standalone [*Service] from cfg without booting a
// Laravel application.
func NewService(cfg Config) (*Service, error) {
	cloned := cfg.Clone()
	inliner, err := cloned.BuildInliner()
	if err != nil {
		return nil, err
	}
	return &Service{
		cfg:     cloned,
		inliner: inliner,
	}, nil
}

// From returns the [*Service] registered on ctx's Laravel application.
//
// Like [laravel.ServicesOf], From panics when ctx does not carry an
// application scope or when [New] was not installed in laravel.Options.Packages.
func From(ctx context.Context) *Service {
	return laravel.ServicesOf[*Service](ctx)
}

// Config returns a copy of the resolved [Config].
func (s *Service) Config() Config {
	return s.cfg.Clone()
}

// Inliner returns the underlying framework-free [*mailcssinliner.Inliner].
func (s *Service) Inliner() *mailcssinliner.Inliner {
	return s.inliner
}

// Close releases any held directory handles opened for AllowedLinkDirs.
//
// [laravel.App.Close] does not close package services automatically; call
// From(ctx).Close() during application shutdown if AllowedLinkDirs is
// configured and you want to release directory handles eagerly.
func (s *Service) Close() error {
	if s == nil || s.inliner == nil {
		return nil
	}
	return s.inliner.Close()
}

// InlineHTML inlines CSS into raw HTML markup using the service's configured
// stylesheets and options.
func (s *Service) InlineHTML(html string) (string, error) {
	return s.inliner.Inline(html)
}

// InlineHTMLWithCSS inlines CSS into raw HTML markup with extraCSS appended
// after configured files and allowed stylesheet links.
func (s *Service) InlineHTMLWithCSS(html, extraCSS string) (string, error) {
	return s.inliner.InlineWithCSS(html, extraCSS)
}

// InlineEmail returns a shallow copy of email with its HTML body inlined.
//
// Plain-text-only emails and empty-body emails (email.HTML == "") are returned
// as an unmodified copy without invoking the CSS inliner. Plain-text bodies,
// file attachments, inline CID images, recipients, subject, headers, tags,
// transport options, and mailable metadata are preserved.
//
// PHP equivalent: CssInlinerPlugin::handleSymfonyEmail.
func (s *Service) InlineEmail(email *mail.Email) (*mail.Email, error) {
	if email == nil {
		return nil, ErrNilEmail
	}
	out := cloneEmail(email)
	if out.HTML == "" {
		return out, nil
	}
	inlined, err := s.inliner.Inline(out.HTML)
	if err != nil {
		return nil, err
	}
	out.HTML = inlined
	return out, nil
}

// InlineMessage returns a copy of msg with msg.HTML inlined when non-empty.
// Messages that render a template via msg.View without msg.HTML should use
// [PendingMailer.Send], [PendingMailer.Queue], or [PendingMailer.Render] so
// inlining runs after the view renders.
func (s *Service) InlineMessage(msg mail.Message) (mail.Message, error) {
	out := msg
	out.ReplyTo = slices.Clone(msg.ReplyTo)
	out.To = slices.Clone(msg.To)
	out.CC = slices.Clone(msg.CC)
	out.BCC = slices.Clone(msg.BCC)
	out.Attachments = slices.Clone(msg.Attachments)
	out.Inline = maps.Clone(msg.Inline)
	out.Headers = maps.Clone(msg.Headers)
	out.Tags = maps.Clone(msg.Tags)
	out.Options = slices.Clone(msg.Options)

	if out.HTML == "" {
		return out, nil
	}
	inlined, err := s.inliner.Inline(out.HTML)
	if err != nil {
		return mail.Message{}, err
	}
	out.HTML = inlined
	return out, nil
}

// WrapTransport wraps next in a [mail.Transport] that inlines each rendered
// email's HTML body before delegating to next.Send.
func (s *Service) WrapTransport(next mail.Transport) (mail.Transport, error) {
	if next == nil {
		return nil, ErrNilTransport
	}
	return &Transport{
		service: s,
		next:    next,
	}, nil
}

// Transport is a [mail.Transport] middleware that inlines CSS on every email
// before passing it to the wrapped transport.
type Transport struct {
	service *Service
	next    mail.Transport
}

// Send inlines CSS into email's HTML body and forwards the copy to the wrapped
// transport without mutating the caller's *mail.Email.
func (t *Transport) Send(ctx context.Context, email *mail.Email) error {
	if t == nil || t.next == nil {
		return ErrNilTransport
	}
	inlined, err := t.service.InlineEmail(email)
	if err != nil {
		return err
	}
	return t.next.Send(ctx, inlined)
}

// ---------------------------------------------------------------------------
// Fluent PendingMailer mirroring go.laravel.com/mail
// ---------------------------------------------------------------------------

// PendingMailer renders a [mail.Mailable], inlines CSS into its rendered HTML
// body, and delivers or queues the resulting [*mail.Email] through Laravel for
// Go's mailer.
//
// Because go.laravel.com v0.5.0 does not expose a pre-send mail event equivalent
// to PHP's MessageSending, PendingMailer is the primary way to send or queue
// CSS-inlined emails while preserving views, plain-text alternatives,
// attachments, inline CID images, transport options, and mailtest fakes.
//
// Every builder method returns a modified copy without mutating the receiver.
type PendingMailer struct {
	service *Service
	mailer  *mail.Mailer
}

// To starts a [PendingMailer] addressed to recipients using the application's
// registered [*Service] and default mailer.
func To(recipients ...mail.Recipient) *PendingMailer {
	return (&PendingMailer{mailer: mail.To(recipients...)})
}

// Use starts a [PendingMailer] delivering through the named mailer using the
// application's registered [*Service].
func Use(name string) *PendingMailer {
	return (&PendingMailer{mailer: mail.Use(name)})
}

// Send renders mailable, inlines CSS using the application's registered
// [*Service], and delivers it through the default mailer. It panics if ctx
// does not carry an application scope with [New] installed.
func Send(ctx context.Context, mailable mail.Mailable) error {
	return (&PendingMailer{}).Send(ctx, mailable)
}

// Queue renders mailable, inlines CSS using the application's registered
// [*Service], and enqueues the resulting email for background delivery. It
// panics if ctx does not carry an application scope with [New] installed.
func Queue(ctx context.Context, mailable mail.Mailable) error {
	return (&PendingMailer{}).Queue(ctx, mailable)
}

// Render renders mailable and inlines CSS using the application's registered
// [*Service] without sending it. It panics if ctx does not carry an
// application scope with [New] installed.
func Render(ctx context.Context, mailable mail.Mailable) (*mail.Email, error) {
	return (&PendingMailer{}).Render(ctx, mailable)
}

// To starts a [PendingMailer] bound to s and addressed to recipients.
func (s *Service) To(recipients ...mail.Recipient) *PendingMailer {
	return &PendingMailer{service: s, mailer: mail.To(recipients...)}
}

// Use starts a [PendingMailer] bound to s delivering through the named mailer.
func (s *Service) Use(name string) *PendingMailer {
	return &PendingMailer{service: s, mailer: mail.Use(name)}
}

// Mailer starts a [PendingMailer] bound to s and a specific [*mail.Mailer].
func (s *Service) Mailer(m *mail.Mailer) *PendingMailer {
	return &PendingMailer{service: s, mailer: m}
}

// Send renders mailable, inlines CSS with s, and delivers it via the default
// mailer on ctx.
func (s *Service) Send(ctx context.Context, mailable mail.Mailable) error {
	return (&PendingMailer{service: s}).Send(ctx, mailable)
}

// Queue renders mailable, inlines CSS with s, and enqueues it via the default
// mailer on ctx.
func (s *Service) Queue(ctx context.Context, mailable mail.Mailable) error {
	return (&PendingMailer{service: s}).Queue(ctx, mailable)
}

// Render renders mailable and inlines CSS with s without sending it.
func (s *Service) Render(ctx context.Context, mailable mail.Mailable) (*mail.Email, error) {
	return (&PendingMailer{service: s}).Render(ctx, mailable)
}

// To returns a copy of p with recipients appended to its To list.
func (p *PendingMailer) To(recipients ...mail.Recipient) *PendingMailer {
	return &PendingMailer{service: p.service, mailer: p.baseMailer().To(recipients...)}
}

// CC returns a copy of p with recipients appended to its CC list.
func (p *PendingMailer) CC(recipients ...mail.Recipient) *PendingMailer {
	return &PendingMailer{service: p.service, mailer: p.baseMailer().CC(recipients...)}
}

// BCC returns a copy of p with recipients appended to its BCC list.
func (p *PendingMailer) BCC(recipients ...mail.Recipient) *PendingMailer {
	return &PendingMailer{service: p.service, mailer: p.baseMailer().BCC(recipients...)}
}

// Use returns a copy of p delivering through the configured mailer named name.
func (p *PendingMailer) Use(name string) *PendingMailer {
	return &PendingMailer{service: p.service, mailer: p.baseMailer().Use(name)}
}

// OnConnection returns a copy of p whose Queue pushes jobs to connection.
func (p *PendingMailer) OnConnection(name string) *PendingMailer {
	return &PendingMailer{service: p.service, mailer: p.baseMailer().OnConnection(name)}
}

// OnQueue returns a copy of p whose Queue pushes jobs to queue.
func (p *PendingMailer) OnQueue(name string) *PendingMailer {
	return &PendingMailer{service: p.service, mailer: p.baseMailer().OnQueue(name)}
}

// Delay returns a copy of p whose Queue delays delivery by d.
func (p *PendingMailer) Delay(d time.Duration) *PendingMailer {
	return &PendingMailer{service: p.service, mailer: p.baseMailer().Delay(d)}
}

// Render builds, validates, and renders mailable through Laravel's mailer,
// then inlines CSS into the rendered HTML body. When p was not created from a
// [*Service], Render panics if ctx carries no application with [New] installed.
func (p *PendingMailer) Render(ctx context.Context, mailable mail.Mailable) (*mail.Email, error) {
	svc := p.resolveService(ctx)
	email, err := p.baseMailer().Render(ctx, mailable)
	if err != nil {
		return nil, err
	}
	return svc.InlineEmail(email)
}

// Send renders mailable, inlines CSS into its HTML body, and delivers it
// synchronously through the selected transport (or active mailtest fake). When
// p was not created from a [*Service], Send panics if ctx carries no
// application with [New] installed.
func (p *PendingMailer) Send(ctx context.Context, mailable mail.Mailable) error {
	m := p.baseMailer()
	svc := p.resolveService(ctx)
	email, err := m.Render(ctx, mailable)
	if err != nil {
		return err
	}
	inlined, err := svc.InlineEmail(email)
	if err != nil {
		return err
	}
	return m.SendEmail(ctx, inlined)
}

// Queue renders mailable, inlines CSS into its HTML body, and enqueues the
// rendered email for background delivery (or records it in an active mailtest
// fake). When p was not created from a [*Service], Queue panics if ctx carries
// no application with [New] installed.
func (p *PendingMailer) Queue(ctx context.Context, mailable mail.Mailable) error {
	m := p.baseMailer()
	svc := p.resolveService(ctx)
	email, err := m.Render(ctx, mailable)
	if err != nil {
		return err
	}
	inlined, err := svc.InlineEmail(email)
	if err != nil {
		return err
	}
	return m.QueueEmail(ctx, inlined)
}

func (p *PendingMailer) baseMailer() *mail.Mailer {
	if p != nil && p.mailer != nil {
		return p.mailer
	}
	return new(mail.Mailer)
}

func (p *PendingMailer) resolveService(ctx context.Context) *Service {
	if p != nil && p.service != nil {
		return p.service
	}
	return From(ctx)
}

func cloneEmail(email *mail.Email) *mail.Email {
	out := *email
	out.ReplyTo = slices.Clone(email.ReplyTo)
	out.To = slices.Clone(email.To)
	out.CC = slices.Clone(email.CC)
	out.BCC = slices.Clone(email.BCC)
	out.Attachments = slices.Clone(email.Attachments)
	out.Headers = maps.Clone(email.Headers)
	out.Tags = maps.Clone(email.Tags)
	out.Options = slices.Clone(email.Options)
	return &out
}
