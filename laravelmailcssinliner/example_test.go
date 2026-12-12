package laravelmailcssinliner_test

import (
	"context"
	"fmt"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/mail"

	"github.com/bowerbird-si/laravel-go-mail-css-inliner/laravelmailcssinliner"
)

func ExampleNew() {
	app, err := laravel.New(laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV":           "testing",
			"APP_KEY":           "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"MAIL_MAILER":       "log",
			"MAIL_FROM_ADDRESS": "sender@example.test",
		}),
		Packages: []laravel.Package{
			laravelmailcssinliner.New(func(cfg *laravelmailcssinliner.Config) {
				cfg.CSS = append(cfg.CSS, ".cta { color: #ffffff; background-color: #1d4ed8; }")
			}),
		},
	})
	if err != nil {
		panic(err)
	}
	defer func() { _ = app.Close() }()

	ctx := app.Context(context.Background())
	email, err := laravelmailcssinliner.To(mail.Addr("recipient@example.test")).Render(ctx, mail.Message{
		Subject: "Welcome",
		HTML:    `<!DOCTYPE html><html><head><style>h1 { color: #111111; }</style></head><body><h1>Hello</h1><a class="cta">Go</a></body></html>`,
		Text:    "Hello",
	})
	if err != nil {
		panic(err)
	}

	fmt.Println(strings.Contains(email.HTML, `style="color: #111111;"`))
	fmt.Println(strings.Contains(email.HTML, `background-color: #1d4ed8`))
	fmt.Println(email.Text)
	// Output:
	// true
	// true
	// Hello
}
