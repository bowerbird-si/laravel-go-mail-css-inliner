package laravelmailcssinliner_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	lmail "go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"golang.org/x/net/html"

	"github.com/bowerbird-si/laravel-go-mail-css-inliner/laravelmailcssinliner"
)

type mailFixtureFile struct {
	Cases []mailFixtureCase `json:"cases"`
}

type mailFixtureCase struct {
	ID  string            `json:"id"`
	In  mailFixtureInput  `json:"in"`
	Out mailFixtureOutput `json:"out"`
}

type mailFixtureInput struct {
	HTML        *string           `json:"html"`
	Text        *string           `json:"text"`
	CSSFiles    []cssFileInput    `json:"css_files"`
	LinkedFiles map[string]string `json:"linked_files"`
	Attachments []attachmentInput `json:"attachments"`
}

type cssFileInput struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

type attachmentInput struct {
	Filename    string `json:"filename"`
	ContentType string `json:"content_type"`
	Body        string `json:"body"`
}

type mailFixtureOutput struct {
	HTML        *string            `json:"html"`
	Text        *string            `json:"text"`
	Attachments []attachmentOutput `json:"attachments"`
	DOM         *domSummary        `json:"dom"`
	Throws      *phpThrows         `json:"throws"`
}

type attachmentOutput struct {
	Filename string `json:"filename"`
	Body     string `json:"body"`
}

type phpThrows struct {
	Class string `json:"class"`
}

type domSummary struct {
	StyledElements []styledElement     `json:"styled_elements"`
	StyleTagCount  int                 `json:"style_tag_count"`
	RemainingLinks []map[string]string `json:"remaining_links"`
}

type styledElement struct {
	Tag          string            `json:"tag"`
	ID           *string           `json:"id"`
	Class        *string           `json:"class"`
	Declarations map[string]string `json:"declarations"`
}

func loadMailCases(t *testing.T) []mailFixtureCase {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "testdata", "conformance", "mail-messages.json"))
	if err != nil {
		t.Fatalf("read mail-messages.json: %v", err)
	}
	var parsed mailFixtureFile
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("parse mail-messages.json: %v", err)
	}
	return parsed.Cases
}

func findMailCase(t *testing.T, id string) mailFixtureCase {
	t.Helper()
	for _, c := range loadMailCases(t) {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("mail fixture case %q not found", id)
	return mailFixtureCase{}
}

func prepareCaseClient(t *testing.T, c mailFixtureCase) (*laraveltest.Client, *mailtest.Fake) {
	t.Helper()
	dir := t.TempDir()
	var cssFiles []string
	var linkDirs []string

	for _, f := range c.In.CSSFiles {
		dest := filepath.Join(dir, "configured", filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			t.Fatalf("mkdir configured css: %v", err)
		}
		if err := os.WriteFile(dest, []byte(f.Content), 0o600); err != nil {
			t.Fatalf("write configured css: %v", err)
		}
		cssFiles = append(cssFiles, dest)
	}

	if len(c.In.LinkedFiles) > 0 {
		linkRoot := filepath.Join(dir, "linked")
		for relPath, content := range c.In.LinkedFiles {
			dest := filepath.Join(linkRoot, filepath.FromSlash(relPath))
			if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
				t.Fatalf("mkdir linked css: %v", err)
			}
			if err := os.WriteFile(dest, []byte(content), 0o600); err != nil {
				t.Fatalf("write linked css: %v", err)
			}
		}
		linkDirs = append(linkDirs, linkRoot)
	}

	client := laraveltest.New(t, laravel.Options{
		Env: config.NewEnv(map[string]string{
			"APP_ENV":           "testing",
			"APP_KEY":           "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
			"MAIL_MAILER":       "log",
			"MAIL_FROM_ADDRESS": "sender@example.test",
		}),
		Packages: []laravel.Package{
			laravelmailcssinliner.New(func(cfg *laravelmailcssinliner.Config) {
				cfg.CSSFiles = cssFiles
				cfg.AllowedLinkDirs = linkDirs
			}),
		},
	})
	sent := mailtest.New(client)
	return client, sent
}

func buildMessageFromCase(c mailFixtureCase) lmail.Message {
	msg := lmail.Message{
		Subject: "Conformance " + c.ID,
	}
	if c.In.HTML != nil {
		msg.HTML = *c.In.HTML
	}
	if c.In.Text != nil {
		msg.Text = *c.In.Text
	}
	for _, a := range c.In.Attachments {
		msg.Attachments = append(msg.Attachments, lmail.AttachData([]byte(a.Body), a.Filename).WithMime(a.ContentType))
	}
	return msg
}

func inspectHTMLDOM(t *testing.T, markup string) domSummary {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(markup))
	if err != nil {
		t.Fatalf("parse output html: %v", err)
	}
	summary := domSummary{
		StyledElements: []styledElement{},
		RemainingLinks: []map[string]string{},
	}
	stack := []*html.Node{doc}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node.Type == html.ElementNode {
			tag := strings.ToLower(node.Data)
			var id, class, style *string
			linkAttrs := map[string]string{}
			for _, a := range node.Attr {
				key := strings.ToLower(a.Key)
				val := a.Val
				switch key {
				case "id":
					if id == nil {
						v := val
						id = &v
					}
				case "class":
					if class == nil {
						v := val
						class = &v
					}
				case "style":
					if style == nil {
						v := val
						style = &v
					}
				}
				if tag == "link" && (key == "rel" || key == "type" || key == "href" || key == "itemprop") {
					if _, ok := linkAttrs[key]; !ok {
						linkAttrs[key] = val
					}
				}
			}
			if tag == "style" {
				summary.StyleTagCount++
			}
			if tag == "link" {
				summary.RemainingLinks = append(summary.RemainingLinks, linkAttrs)
			}
			if style != nil {
				summary.StyledElements = append(summary.StyledElements, styledElement{
					Tag:          tag,
					ID:           id,
					Class:        class,
					Declarations: parseStyleMap(*style),
				})
			}
		}
		for c := node.LastChild; c != nil; c = c.PrevSibling {
			stack = append(stack, c)
		}
	}
	return summary
}

func parseStyleMap(raw string) map[string]string {
	decls := map[string]string{}
	for part := range strings.SplitSeq(raw, ";") {
		trimmed := strings.TrimSpace(part)
		if trimmed == "" {
			continue
		}
		prop, val, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		decls[strings.ToLower(strings.TrimSpace(prop))] = strings.Join(strings.Fields(val), " ")
	}
	return decls
}

func assertHTMLDOMMatches(t *testing.T, id, actualHTML string, expected *domSummary) {
	t.Helper()
	actual := inspectHTMLDOM(t, actualHTML)
	if actual.StyleTagCount != expected.StyleTagCount {
		t.Fatalf("%s: style tag count got %d, want %d\nhtml:\n%s", id, actual.StyleTagCount, expected.StyleTagCount, actualHTML)
	}
	if len(actual.RemainingLinks) != len(expected.RemainingLinks) {
		t.Fatalf("%s: remaining links count got %d, want %d", id, len(actual.RemainingLinks), len(expected.RemainingLinks))
	}
	for i := range actual.RemainingLinks {
		if !maps.Equal(actual.RemainingLinks[i], expected.RemainingLinks[i]) {
			t.Fatalf("%s: remaining link[%d] got %v, want %v", id, i, actual.RemainingLinks[i], expected.RemainingLinks[i])
		}
	}
	if len(actual.StyledElements) != len(expected.StyledElements) {
		t.Fatalf("%s: styled elements count got %d, want %d\nhtml:\n%s", id, len(actual.StyledElements), len(expected.StyledElements), actualHTML)
	}
	for i := range actual.StyledElements {
		got := actual.StyledElements[i]
		want := expected.StyledElements[i]
		if got.Tag != want.Tag || !reflect.DeepEqual(got.Declarations, want.Declarations) {
			t.Fatalf("%s: styled element[%d] got <%s> %v, want <%s> %v", id, i, got.Tag, got.Declarations, want.Tag, want.Declarations)
		}
	}
}

type mimePart struct {
	contentType string
	filename    string
	contentID   string
	body        string
	children    []mimePart
}

func parseMIMETree(t *testing.T, raw []byte) mimePart {
	t.Helper()
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("parse RFC 5322 MIME: %v", err)
	}
	return parseMIMEPart(
		t,
		msg.Header.Get("Content-Type"),
		msg.Header.Get("Content-Disposition"),
		msg.Header.Get("Content-ID"),
		msg.Header.Get("Content-Transfer-Encoding"),
		msg.Body,
	)
}

func parseMIMEPart(t *testing.T, ctHeader, cdHeader, cidHeader, cteHeader string, body io.Reader) mimePart {
	t.Helper()
	mediaType, params, err := mime.ParseMediaType(ctHeader)
	if err != nil {
		t.Fatalf("parse Content-Type %q: %v", ctHeader, err)
	}
	part := mimePart{
		contentType: mediaType,
		contentID:   strings.Trim(cidHeader, "<>"),
	}
	if cdHeader != "" {
		if _, cdParams, cdErr := mime.ParseMediaType(cdHeader); cdErr == nil {
			part.filename = cdParams["filename"]
		}
	}
	if strings.HasPrefix(mediaType, "multipart/") {
		mr := multipart.NewReader(body, params["boundary"])
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatalf("read multipart child: %v", err)
			}
			child := parseMIMEPart(
				t,
				p.Header.Get("Content-Type"),
				p.Header.Get("Content-Disposition"),
				p.Header.Get("Content-ID"),
				p.Header.Get("Content-Transfer-Encoding"),
				p,
			)
			part.children = append(part.children, child)
		}
		return part
	}
	reader := body
	switch strings.ToLower(strings.TrimSpace(cteHeader)) {
	case "base64":
		reader = base64.NewDecoder(base64.StdEncoding, body)
	case "quoted-printable":
		reader = quotedprintable.NewReader(body)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("read part body: %v", err)
	}
	part.body = string(data)
	return part
}

func collectAttachmentBodies(root mimePart) map[string]string {
	out := map[string]string{}
	var walk func(p mimePart)
	walk = func(p mimePart) {
		if p.filename != "" {
			out[p.filename] = p.body
		}
		for _, c := range p.children {
			walk(c)
		}
	}
	walk(root)
	return out
}

func TestMailHTMLBodyMatchesPHPFixtures(t *testing.T) {
	for _, id := range []string{
		"mail:html-only",
		"mail:html-with-configured-css",
		"mail:html-with-link",
		"mail:laravel-message-sending",
	} {
		t.Run(id, func(t *testing.T) {
			c := findMailCase(t, id)
			client, sent := prepareCaseClient(t, c)

			err := laravelmailcssinliner.To(lmail.Addr("recipient@example.test")).
				Send(client.Context(), buildMessageFromCase(c))
			if err != nil {
				t.Fatalf("Send failed: %v", err)
			}

			emails := sent.Emails()
			if len(emails) != 1 {
				t.Fatalf("expected 1 sent email, got %d", len(emails))
			}
			assertHTMLDOMMatches(t, id, emails[0].HTML, c.Out.DOM)
			if c.In.Text != nil && emails[0].Text != *c.In.Text {
				t.Fatalf("%s: text body got %q, want %q", id, emails[0].Text, *c.In.Text)
			}
		})
	}
}

func TestMailPlainTextOnlyRemainsUnmodified(t *testing.T) {
	for _, id := range []string{
		"mail:plain-text-only",
		"mail:plain-text-with-attachment",
	} {
		t.Run(id, func(t *testing.T) {
			c := findMailCase(t, id)
			client, sent := prepareCaseClient(t, c)

			err := laravelmailcssinliner.To(lmail.Addr("recipient@example.test")).
				Send(client.Context(), buildMessageFromCase(c))
			if err != nil {
				t.Fatalf("Send failed: %v", err)
			}

			emails := sent.Emails()
			if len(emails) != 1 {
				t.Fatalf("expected 1 sent email, got %d", len(emails))
			}
			if emails[0].HTML != "" {
				t.Fatalf("expected empty HTML for plain-text email, got %q", emails[0].HTML)
			}
			if emails[0].Text != *c.Out.Text {
				t.Fatalf("text body got %q, want %q", emails[0].Text, *c.Out.Text)
			}
			if len(emails[0].Attachments) != len(c.Out.Attachments) {
				t.Fatalf("attachment count got %d, want %d", len(emails[0].Attachments), len(c.Out.Attachments))
			}
		})
	}
}

func TestMailMultipartAlternativeInlinesHTMLAndKeepsText(t *testing.T) {
	for _, id := range []string{
		"mail:multipart-alternative",
		"mail:multipart-alternative-with-attachment",
	} {
		t.Run(id, func(t *testing.T) {
			c := findMailCase(t, id)
			client, sent := prepareCaseClient(t, c)

			err := laravelmailcssinliner.To(lmail.Addr("recipient@example.test")).
				Send(client.Context(), buildMessageFromCase(c))
			if err != nil {
				t.Fatalf("Send failed: %v", err)
			}

			emails := sent.Emails()
			if len(emails) != 1 {
				t.Fatalf("expected 1 sent email, got %d", len(emails))
			}
			assertHTMLDOMMatches(t, id, emails[0].HTML, c.Out.DOM)
			if emails[0].Text != *c.Out.Text {
				t.Fatalf("text part modified: got %q, want %q", emails[0].Text, *c.Out.Text)
			}

			rawMIME, err := emails[0].MIME(client.Context())
			if err != nil {
				t.Fatalf("MIME encode failed: %v", err)
			}
			tree := parseMIMETree(t, rawMIME)
			if len(c.Out.Attachments) == 0 && tree.contentType != "multipart/alternative" {
				t.Fatalf("expected multipart/alternative, got %s", tree.contentType)
			}
			if len(c.Out.Attachments) > 0 && tree.contentType != "multipart/mixed" {
				t.Fatalf("expected multipart/mixed, got %s", tree.contentType)
			}
		})
	}
}

func TestMailAttachmentsAndInlineImagesPreserved(t *testing.T) {
	for _, id := range []string{
		"mail:html-with-attachment",
		"mail:multipart-alternative-with-attachment",
		"mail:plain-text-with-attachment",
	} {
		t.Run(id, func(t *testing.T) {
			c := findMailCase(t, id)
			client, sent := prepareCaseClient(t, c)

			err := laravelmailcssinliner.To(lmail.Addr("recipient@example.test")).
				Send(client.Context(), buildMessageFromCase(c))
			if err != nil {
				t.Fatalf("Send failed: %v", err)
			}

			email := sent.Emails()[0]
			if c.Out.DOM != nil {
				assertHTMLDOMMatches(t, id, email.HTML, c.Out.DOM)
			}
			rawMIME, err := email.MIME(client.Context())
			if err != nil {
				t.Fatalf("MIME encode failed: %v", err)
			}
			tree := parseMIMETree(t, rawMIME)
			gotAtt := collectAttachmentBodies(tree)
			for _, want := range c.Out.Attachments {
				body, ok := gotAtt[want.Filename]
				if !ok {
					t.Fatalf("%s: attachment %q missing from MIME tree", id, want.Filename)
				}
				if strings.TrimSpace(body) != want.Body {
					t.Fatalf("%s: attachment %q body got %q, want %q", id, want.Filename, body, want.Body)
				}
			}
		})
	}

	// Verify inline CID images stay in multipart/related alongside inlined HTML.
	t.Run("inline-cid-image", func(t *testing.T) {
		client := laraveltest.New(t, laravel.Options{
			Env: config.NewEnv(map[string]string{
				"APP_ENV":           "testing",
				"APP_KEY":           "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
				"MAIL_MAILER":       "log",
				"MAIL_FROM_ADDRESS": "sender@example.test",
			}),
			Packages: []laravel.Package{laravelmailcssinliner.New()},
		})
		sent := mailtest.New(client)

		err := laravelmailcssinliner.To(lmail.Addr("recipient@example.test")).Send(client.Context(), lmail.Message{
			Subject: "Inline image",
			HTML:    `<!DOCTYPE html><html><head><style>.logo { width: 48px; }</style></head><body><img class="logo" src="cid:brand-logo"></body></html>`,
			Text:    "Logo",
			Inline: map[string]lmail.Attachment{
				"brand-logo": lmail.AttachData([]byte("PNGDATA"), "logo.png").WithMime("image/png"),
			},
		})
		if err != nil {
			t.Fatalf("Send failed: %v", err)
		}

		email := sent.Emails()[0]
		if !strings.Contains(email.HTML, `width: 48px`) {
			t.Fatalf("expected inlined img width: %s", email.HTML)
		}
		rawMIME, err := email.MIME(client.Context())
		if err != nil {
			t.Fatalf("MIME encode: %v", err)
		}
		tree := parseMIMETree(t, rawMIME)
		if tree.contentType != "multipart/related" {
			t.Fatalf("expected multipart/related for inline image, got %s", tree.contentType)
		}
		foundCID := false
		for _, child := range tree.children {
			if child.contentID == "brand-logo" && child.body == "PNGDATA" {
				foundCID = true
			}
		}
		if !foundCID {
			t.Fatalf("expected inline part with Content-ID brand-logo and PNGDATA body, got %+v", tree.children)
		}
	})
}

func TestMailEmptyBodyPassesThroughWithoutInlining(t *testing.T) {
	c := findMailCase(t, "mail:empty-body")
	if c.Out.Throws == nil || !strings.Contains(c.Out.Throws.Class, "LogicException") {
		t.Fatalf("expected PHP fixture to record LogicException, got %+v", c.Out.Throws)
	}

	client, sent := prepareCaseClient(t, c)
	err := laravelmailcssinliner.To(lmail.Addr("recipient@example.test")).
		Send(client.Context(), lmail.Message{Subject: "Provider template"})
	if err != nil {
		t.Fatalf("expected empty-body email to pass through cleanly, got %v", err)
	}
	emails := sent.Emails()
	if len(emails) != 1 {
		t.Fatalf("expected 1 sent email, got %d", len(emails))
	}
	if emails[0].HTML != "" || emails[0].Text != "" {
		t.Fatalf("expected empty HTML and Text, got html=%q text=%q", emails[0].HTML, emails[0].Text)
	}
}
