package mailcssinliner

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/PuerkitoBio/goquery"
	"github.com/vanng822/go-premailer/premailer"
	"golang.org/x/net/html"
)

const maxElementDeclarationWork = 2_000_000

// Inliner inlines CSS from <style> blocks, explicitly configured CSS files,
// and (when opted in) allowed <link rel="stylesheet"> tags into HTML style
// attributes.
//
// PHP equivalent: Fedeisas\LaravelMailCssInliner\CssInlinerPlugin.
//
// Inliner is safe for concurrent use across goroutines. Call [Inliner.Close]
// when done if [WithAllowedLinkDir] was configured and you want to release
// directory handles immediately rather than waiting for garbage collection.
type Inliner struct {
	mu              sync.RWMutex
	closed          bool
	configuredCSS   string
	allowedLinkDirs []*os.Root
	loader          StylesheetLoader
	options         Options
}

// New constructs an [Inliner] with the supplied options.
//
// Configured CSS files are opened nonblockingly, checked as regular UTF-8
// files, loaded within [Options.MaxCSSBytes], and validated for safe CSS
// property names before returning. Configured allowed link directories are
// opened once as held [os.Root] capability handles.
func New(opts ...Option) (*Inliner, error) {
	cfg := builderConfig{
		options: DefaultOptions(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	if err := validateOptions(cfg.options); err != nil {
		return nil, err
	}

	var configured strings.Builder
	for _, src := range cfg.sources {
		switch src.kind {
		case cssSourceFile:
			content, err := readConfiguredCSSFile(src.value, configured.Len(), cfg.options.MaxCSSBytes)
			if err != nil {
				return nil, err
			}
			if err := appendBoundedCSS(&configured, content, cfg.options.MaxCSSBytes); err != nil {
				return nil, err
			}
		case cssSourceRaw:
			if err := appendBoundedCSS(&configured, src.value, cfg.options.MaxCSSBytes); err != nil {
				return nil, err
			}
		}
	}

	// Validate configured CSS at build time so bad configuration fails fast.
	buildBudget := newCSSBudget(cfg.options.MaxCSSRules, cfg.options.MaxCSSDeclarations)
	if _, err := validateCSSStylesheet(configured.String(), buildBudget); err != nil {
		return nil, err
	}

	roots := make([]*os.Root, 0, len(cfg.allowedLinkDirs))
	for _, dir := range cfg.allowedLinkDirs {
		root, err := openAllowedDir(dir)
		if err != nil {
			for _, opened := range roots {
				_ = opened.Close()
			}
			return nil, err
		}
		roots = append(roots, root)
	}

	return &Inliner{
		configuredCSS:   configured.String(),
		allowedLinkDirs: roots,
		loader:          cfg.loader,
		options:         cfg.options,
	}, nil
}

// FromCSSFiles constructs an [Inliner] that always includes the listed CSS
// files in order.
//
// PHP equivalent: new CssInlinerPlugin($filesToInline).
func FromCSSFiles(paths ...string) (*Inliner, error) {
	return New(WithCSSFiles(paths...))
}

// Close releases any directory handles opened for [WithAllowedLinkDir]. It is
// safe to call Close multiple times.
func (in *Inliner) Close() error {
	if in == nil {
		return nil
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.closed {
		return nil
	}
	in.closed = true
	var errs []error
	for _, root := range in.allowedLinkDirs {
		if err := root.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	in.allowedLinkDirs = nil
	return errors.Join(errs...)
}

// ConfiguredCSS returns the pre-loaded CSS concatenated from configured files
// and raw CSS options.
func (in *Inliner) ConfiguredCSS() string {
	return in.configuredCSS
}

// Options returns a copy of the active [Options].
func (in *Inliner) Options() Options {
	return in.options
}

// Inline inlines CSS from <style> blocks, configured CSS files, and allowed
// <link rel="stylesheet"> tags into inputHTML. Empty input returns an empty
// string without error.
func (in *Inliner) Inline(inputHTML string) (string, error) {
	return in.InlineWithCSS(inputHTML, "")
}

// InlineWithCSS inlines CSS into inputHTML with extraCSS appended after
// configured CSS files and <link rel="stylesheet"> stylesheets.
func (in *Inliner) InlineWithCSS(inputHTML, extraCSS string) (string, error) {
	if in == nil {
		return "", &Error{
			Kind:    ErrInline,
			Message: "nil Inliner",
		}
	}

	in.mu.RLock()
	defer in.mu.RUnlock()

	if in.closed {
		return "", &Error{
			Kind:    ErrInline,
			Message: "inliner has been closed",
		}
	}

	opts := in.options
	if len(inputHTML) > opts.MaxHTMLBytes {
		return "", &Error{
			Kind:    ErrHTMLTooLarge,
			Message: fmt.Sprintf("HTML size %d exceeds limit %d", len(inputHTML), opts.MaxHTMLBytes),
		}
	}
	if inputHTML == "" {
		return "", nil
	}

	inspected, err := inspectHTML(inputHTML, opts)
	if err != nil {
		return "", err
	}

	if len(inspected.stylesheetLinks) > opts.MaxLinkTags {
		return "", &Error{
			Kind:    ErrTooManyStylesheetLinks,
			Message: fmt.Sprintf("found %d stylesheet link tags, limit is %d", len(inspected.stylesheetLinks), opts.MaxLinkTags),
		}
	}

	// Accumulate external CSS in exact cascade order:
	// configured CSS -> <link rel="stylesheet"> CSS -> extraCSS.
	var combinedExternal strings.Builder
	if err := appendBoundedCSS(&combinedExternal, in.configuredCSS, opts.MaxCSSBytes); err != nil {
		return "", err
	}

	if opts.LinkPolicy == LinkPolicyReject {
		for _, link := range inspected.stylesheetLinks {
			cssText, loadErr := in.loadLinkStylesheet(link.href, combinedExternal.Len())
			if loadErr != nil {
				return "", loadErr
			}
			if err := appendBoundedCSS(&combinedExternal, cssText, opts.MaxCSSBytes); err != nil {
				return "", err
			}
		}
	}

	if err := appendBoundedCSS(&combinedExternal, extraCSS, opts.MaxCSSBytes); err != nil {
		return "", err
	}

	// Validate every CSS source (<style> blocks in HTML/SVG, external CSS, and
	// existing inline style="..." attributes) before invoking the inliner.
	budget := newCSSBudget(opts.MaxCSSRules, opts.MaxCSSDeclarations)
	var sanitizedStyleCSS strings.Builder
	for _, block := range inspected.styleBlocks {
		sanitized, valErr := validateCSSStylesheet(block.css, budget)
		if valErr != nil {
			return "", valErr
		}
		if block.active && sanitized != "" {
			sanitizedStyleCSS.WriteString(sanitized)
		}
	}

	sanitizedExternalCSS, err := validateCSSStylesheet(combinedExternal.String(), budget)
	if err != nil {
		return "", err
	}

	// Validate existing inline styles and capture per-node !important inline
	// declarations so they survive inlining unchanged.
	inlineImportant := make(map[*html.Node]map[string]string)
	for node, rawStyle := range inspected.inlineStyleNodes {
		decls, valErr := validateInlineStyle(rawStyle, budget)
		if valErr != nil {
			return "", valErr
		}
		for _, d := range decls {
			if d.important {
				if inlineImportant[node] == nil {
					inlineImportant[node] = make(map[string]string)
				}
				inlineImportant[node][strings.ToLower(d.property)] = d.value
			}
		}
	}

	// Bound combined selector/declaration matching work.
	if inspected.elementCount > 0 && budget.declarations > maxElementDeclarationWork/inspected.elementCount {
		return "", &Error{
			Kind:    ErrOutputTooLarge,
			Message: "element and CSS declaration workload exceeded safe bound",
		}
	}

	// Remove extracted <link rel="stylesheet"> tags when LinkPolicyReject and !KeepLinkTags.
	if opts.LinkPolicy == LinkPolicyReject && !opts.KeepLinkTags {
		for _, link := range inspected.stylesheetLinks {
			if link.node.Parent != nil {
				link.node.Parent.RemoveChild(link.node)
			}
		}
	}

	// Run go-premailer only when there are sanitized CSS rules to inline, or when
	// class/id/style-tag cleanup is explicitly requested.
	hasRulesToInline := sanitizedStyleCSS.Len() > 0 || sanitizedExternalCSS != ""
	if hasRulesToInline {
		if err := applyPremailer(inspected, sanitizedStyleCSS.String(), sanitizedExternalCSS, inlineImportant, opts); err != nil {
			return "", err
		}
	} else {
		// Even with no rules to inline, honor KeepStyleTags=false, KeepClasses=false, KeepIDs=false.
		cleanupDOMWithoutRules(inspected, opts)
	}

	// Serialize DOM through a streaming bounded writer enforcing MaxOutputBytes.
	bw := newBoundedWriter(len(inputHTML), opts.MaxOutputBytes)
	if err := html.Render(bw, inspected.doc); err != nil {
		if bw.exceeded {
			return "", &Error{
				Kind:    ErrOutputTooLarge,
				Message: fmt.Sprintf("inlined HTML exceeded %d bytes", opts.MaxOutputBytes),
			}
		}
		return "", &Error{
			Kind:    ErrInline,
			Message: "failed to render inlined HTML",
			Cause:   err,
		}
	}

	output := bw.buf.String()

	// Defense in depth: reparse serialized output and confirm inlining introduced
	// no HTML attribute other than style.
	if err := verifyInlinedOutput(output, inspected.elementSignatures); err != nil {
		return "", err
	}

	return output, nil
}

func (in *Inliner) loadLinkStylesheet(href string, alreadyUsed int) (string, error) {
	maxCSS := in.options.MaxCSSBytes
	remaining := max(maxCSS-alreadyUsed, 0)

	if in.loader != nil {
		if containsControlChar(href) {
			return "", &Error{
				Kind:    ErrDisallowedStylesheetPath,
				Message: fmt.Sprintf("href %q", sanitizeHref(href)),
			}
		}
		trimmed := strings.TrimSpace(href)
		if trimmed == "" {
			return "", &Error{
				Kind:    ErrDisallowedStylesheetPath,
				Message: fmt.Sprintf("href %q", sanitizeHref(href)),
			}
		}
		cssText, err := in.loader.Load(trimmed, remaining)
		if err != nil {
			if errors.Is(err, ErrCSSTooLarge) ||
				errors.Is(err, ErrRemoteStylesheetDisabled) ||
				errors.Is(err, ErrDisallowedStylesheetPath) ||
				errors.Is(err, ErrLoader) {
				return "", err
			}
			return "", LoaderError(trimmed, err)
		}
		if len(cssText) > remaining {
			return "", &Error{
				Kind:    ErrCSSTooLarge,
				Message: fmt.Sprintf("CSS exceeded %d bytes", maxCSS),
			}
		}
		return cssText, nil
	}

	if isRemoteOrSchemeHref(strings.TrimSpace(href)) {
		return "", &Error{
			Kind:    ErrRemoteStylesheetDisabled,
			Message: fmt.Sprintf("href %q", sanitizeHref(href)),
		}
	}

	return resolveAllowedLink(href, in.allowedLinkDirs, alreadyUsed, maxCSS)
}

func appendBoundedCSS(dest *strings.Builder, chunk string, limit int) error {
	if chunk == "" {
		return nil
	}
	sep := 0
	if dest.Len() > 0 {
		sep = 1
	}
	if len(chunk) > limit-dest.Len()-sep {
		return &Error{
			Kind:    ErrCSSTooLarge,
			Message: fmt.Sprintf("CSS exceeded %d bytes", limit),
		}
	}
	if sep == 1 {
		dest.WriteByte('\n')
	}
	dest.WriteString(chunk)
	return nil
}

func applyPremailer(
	inspected *htmlInspection,
	sanitizedStyleCSS string,
	sanitizedExternalCSS string,
	inlineImportant map[*html.Node]map[string]string,
	opts Options,
) error {
	// Temporarily detach any pre-existing internal marker attributes so they are
	// preserved unmodified across inlining.
	for _, saved := range inspected.savedPremailerIDs {
		removeAttr(saved.node, "pr-el-id")
	}

	// Mark every original <style> block with data-premailer="ignore" so
	// go-premailer preserves their exact DOM positions and contents.
	for _, block := range inspected.styleBlocks {
		setAttr(block.node, "data-premailer", "ignore")
	}

	// Append synthetic <style> node(s) in exact cascade order:
	// active <style> rules first, then external CSS (configured -> link -> extra).
	container := findStyleContainer(inspected.doc)
	if sanitizedStyleCSS != "" {
		appendSyntheticStyle(container, sanitizedStyleCSS)
	}
	if sanitizedExternalCSS != "" {
		appendSyntheticStyle(container, sanitizedExternalCSS)
	}

	doc := goquery.NewDocumentFromNode(inspected.doc)
	pmOpts := premailer.NewOptions(
		premailer.WithCssToAttributes(false),
		premailer.WithRemoveClasses(!opts.KeepClasses),
		premailer.WithKeepBangImportant(true),
	)
	pm := premailer.NewPremailer(doc, pmOpts)
	if _, err := pm.Transform(); err != nil {
		return &Error{
			Kind:    ErrInline,
			Message: "CSS inliner transform failed",
			Cause:   err,
		}
	}

	// Restore original data-premailer attributes on original <style> blocks and
	// remove active original <style> blocks if KeepStyleTags is false.
	for _, block := range inspected.styleBlocks {
		if block.origPremailer == nil {
			removeAttr(block.node, "data-premailer")
		} else {
			setAttr(block.node, "data-premailer", *block.origPremailer)
		}
		if !opts.KeepStyleTags && block.active && block.node.Parent != nil {
			block.node.Parent.RemoveChild(block.node)
		}
	}

	// Remove any synthetic or leftover <style> nodes inserted during transform.
	removeNonOriginalStyleNodes(inspected.doc, inspected.allStyleNodes)

	// Restore pre-existing internal marker attributes.
	for _, saved := range inspected.savedPremailerIDs {
		setAttr(saved.node, "pr-el-id", saved.value)
	}

	// Restore style attributes on elements explicitly marked data-css-inline="ignore".
	for _, snap := range inspected.ignoredElements {
		if snap.hasStyle {
			setAttr(snap.node, "style", snap.style)
		} else {
			removeAttr(snap.node, "style")
		}
	}

	// Post-process modified style attributes:
	// - restore !important on inline declarations that originally carried it;
	// - format according to opts.MinifyCSS;
	// - re-verify property names before serialization;
	// - strip id / class attributes when configured.
	if err := finalizeElementAttributes(inspected, inlineImportant, opts); err != nil {
		return err
	}

	return nil
}

func cleanupDOMWithoutRules(inspected *htmlInspection, opts Options) {
	if !opts.KeepStyleTags {
		for _, block := range inspected.styleBlocks {
			if block.active && block.node.Parent != nil {
				block.node.Parent.RemoveChild(block.node)
			}
		}
	}
	if opts.KeepClasses && opts.KeepIDs {
		return
	}
	stack := []*html.Node{inspected.doc}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node.Type == html.ElementNode {
			if !opts.KeepClasses {
				removeAttr(node, "class")
			}
			if !opts.KeepIDs {
				removeAttr(node, "id")
			}
		}
		for c := node.LastChild; c != nil; c = c.PrevSibling {
			stack = append(stack, c)
		}
	}
}

func finalizeElementAttributes(
	inspected *htmlInspection,
	inlineImportant map[*html.Node]map[string]string,
	opts Options,
) error {
	postBudget := newCSSBudget(maxElementDeclarationWork, maxElementDeclarationWork)
	stack := []*html.Node{inspected.doc}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		if node.Type == html.ElementNode {
			if !opts.KeepClasses {
				removeAttr(node, "class")
			}
			if !opts.KeepIDs {
				removeAttr(node, "id")
			}
			if curStyle, ok := getAttr(node, "style"); ok {
				origStyle, hadOrig := inspected.inlineStyleNodes[node]
				if !hadOrig || curStyle != origStyle {
					decls, err := validateInlineStyle(curStyle, postBudget)
					if err != nil {
						return err
					}
					if impMap := inlineImportant[node]; len(impMap) > 0 {
						for idx := range decls {
							if impVal, isImp := impMap[strings.ToLower(decls[idx].property)]; isImp {
								decls[idx].value = impVal
								decls[idx].important = true
							}
						}
					}
					if len(decls) > 0 {
						setAttr(node, "style", formatStyleDeclarations(decls, opts.MinifyCSS))
					}
				}
			}
		}

		for c := node.LastChild; c != nil; c = c.PrevSibling {
			stack = append(stack, c)
		}
	}
	return nil
}

func findStyleContainer(doc *html.Node) *html.Node {
	var htmlNode *html.Node
	stack := []*html.Node{doc}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node.Type == html.ElementNode && node.Namespace == "" {
			tag := strings.ToLower(node.Data)
			if tag == "head" {
				return node
			}
			if tag == "html" && htmlNode == nil {
				htmlNode = node
			}
		}
		for c := node.LastChild; c != nil; c = c.PrevSibling {
			stack = append(stack, c)
		}
	}
	if htmlNode != nil {
		return htmlNode
	}
	return doc
}

func appendSyntheticStyle(parent *html.Node, cssText string) {
	styleNode := &html.Node{
		Type: html.ElementNode,
		Data: "style",
	}
	styleNode.AppendChild(&html.Node{
		Type: html.TextNode,
		Data: cssText,
	})
	parent.AppendChild(styleNode)
}

func removeNonOriginalStyleNodes(doc *html.Node, original map[*html.Node]struct{}) {
	var toRemove []*html.Node
	stack := []*html.Node{doc}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node.Type == html.ElementNode && strings.EqualFold(node.Data, "style") {
			if _, ok := original[node]; !ok {
				toRemove = append(toRemove, node)
				continue
			}
		}
		for c := node.LastChild; c != nil; c = c.PrevSibling {
			stack = append(stack, c)
		}
	}
	for _, n := range toRemove {
		if n.Parent != nil {
			n.Parent.RemoveChild(n)
		}
	}
}

func getAttr(node *html.Node, key string) (string, bool) {
	for _, a := range node.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val, true
		}
	}
	return "", false
}

func setAttr(node *html.Node, key, val string) {
	for i := range node.Attr {
		if strings.EqualFold(node.Attr[i].Key, key) {
			node.Attr[i].Val = val
			return
		}
	}
	node.Attr = append(node.Attr, html.Attribute{Key: key, Val: val})
}

func removeAttr(node *html.Node, key string) {
	dst := node.Attr[:0]
	for _, a := range node.Attr {
		if !strings.EqualFold(a.Key, key) {
			dst = append(dst, a)
		}
	}
	node.Attr = dst
}
