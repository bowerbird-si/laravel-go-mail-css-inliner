package mailcssinliner_test

import (
	"fmt"
	"strings"

	"github.com/bowerbird-si/laravel-go-mail-css-inliner"
)

// The quick start: the README shows this example, and CI compiles and runs it.
func Example() {
	inliner, err := mailcssinliner.New(
		mailcssinliner.WithCSS(".cta { background-color: #1d4ed8; color: #ffffff; padding: 12px 20px; }"),
	)
	if err != nil {
		panic(err)
	}
	defer func() { _ = inliner.Close() }()

	html := `<!DOCTYPE html>
<html>
<head>
  <style>
    h1 { font-size: 24px; color: #111111; }
    @media (max-width: 600px) { .cta { display: block; } }
  </style>
</head>
<body>
  <h1>Welcome</h1>
  <a class="cta" href="https://example.test/start">Get started</a>
</body>
</html>`

	inlined, err := inliner.Inline(html)
	if err != nil {
		panic(err)
	}

	fmt.Println(strings.Contains(inlined, `style="font-size: 24px; color: #111111;"`))
	fmt.Println(strings.Contains(inlined, `background-color: #1d4ed8`))
	fmt.Println(strings.Contains(inlined, `@media (max-width: 600px)`))
	// Output:
	// true
	// true
	// true
}
