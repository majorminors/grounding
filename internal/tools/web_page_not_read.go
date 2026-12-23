package tools

import (
	"errors"
	"fmt"
	"strings"
)

// When no renderer reads a page, the caller is told plainly that it was
// not read, so that it can find an open copy, or ask its user to open
// the page themselves, instead of quietly settling for a worse source.
// In a research run the ledger keeps every such page and the backbrief
// lists them.
//
// A site turns grounding away in two ways, and they are treated
// differently:
//
//   - A bot check or block page, or HTTP 403, is usually an automatic
//     guess from the server's address or the lack of a browser, not a
//     decision about the person who asked. The ladder climbs: our own
//     browser, then Firecrawl and its proxies, unless the operator
//     turned that last step off (GROUNDING_RETRY_THROUGH_PROXIES).
//   - HTTP 401 (a login is needed), 429 (slow down) and 451 (blocked for
//     legal reasons) say something a browser does not change. The read
//     stops there, whichever renderer was asked for.

// webPageNotReadError says a page was not read, and why.
type webPageNotReadError struct {
	// Reason names each renderer and what became of it: "the plain
	// fetch was answered HTTP 403; crawl4ai is not set up here".
	Reason string
	// Beginning opens the message.
	Beginning string
	// Hint, when set, says what else may read the page.
	Hint string
}

func (notRead *webPageNotReadError) Error() string {
	hint := ""
	if notRead.Hint != "" {
		hint = " " + notRead.Hint + "."
	}
	return fmt.Sprintf("%s: %s. This page was NOT read.%s "+
		"Do not fill the gap with a weaker source without saying so: look for an open copy of the same work, "+
		"or tell the user which page could not be opened, so they can open it in their own browser",
		notRead.Beginning, notRead.Reason, hint)
}

// webPageNotReadIn returns the webPageNotReadError err carries, or nil.
func webPageNotReadIn(err error) *webPageNotReadError {
	var notRead *webPageNotReadError
	if errors.As(err, &notRead) {
		return notRead
	}
	return nil
}

// webPageStatusesThatStopTheRead are the statuses no other renderer is
// tried after, with what each means.
var webPageStatusesThatStopTheRead = map[int]string{
	401: "a login is needed",
	429: "too many requests",
	451: "blocked for legal reasons",
}

// serverErrorIsABotCheck reports a 5xx answer whose body is a bot check:
// Cloudflare has served its challenge as a 503.
func serverErrorIsABotCheck(body string) bool {
	return strings.Contains(strings.ToLower(body), "<title>just a moment") || botCheckOrBlockPagePhrase(body) != ""
}

// rendererInASentence names a renderer as the caller reads it.
func rendererInASentence(renderer string) string {
	switch renderer {
	case WebFetchRendererPlain:
		return "the plain fetch"
	case WebFetchRendererFirecrawl:
		return "Firecrawl"
	}
	return renderer
}

func stoppedWebPageRung(renderer, reason string) webPageRungResult {
	return webPageRungResult{outcome: webPageRungStoppedBySite, reason: reason, err: &webPageNotReadError{
		Beginning: "the site stopped the read",
		Reason:    rendererInASentence(renderer) + " " + reason,
		Hint:      "No other renderer will be tried",
	}}
}

// turnedAwayFromNamedRenderer is the error for a renderer the caller
// named and the site turned away.
func turnedAwayFromNamedRenderer(renderer, reason string) error {
	notRead := &webPageNotReadError{
		Beginning: "the site turned the reader away",
		Reason:    rendererInASentence(renderer) + " " + reason,
		Hint:      `Renderer "auto" (the default) tries the others`,
	}
	if renderer == WebFetchRendererFirecrawl {
		notRead.Hint = "No renderer here gets further"
	}
	return notRead
}
