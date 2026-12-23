package tools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"btr.mt/grounding/internal/backends"
)

var everyRenderer = []string{"", WebFetchRendererPlain, WebFetchRendererCrawl4AI, WebFetchRendererFirecrawl}

func TestSomeAnswersEndTheReadWhicheverRendererIsAskedFor(t *testing.T) {
	for _, status := range []int{401, 429, 451} {
		for _, renderer := range everyRenderer {
			setUp := &ladderSetUp{site: answersStatus(status), crawl4aiResult: crawl4aiReadTheArticle, firecrawlData: firecrawlReadTheArticle}
			_, err := setUp.readers(t).fetchWebPage(context.Background(), WebFetchOptions{URL: ladderTestPageURL, Renderer: renderer})
			if webPageNotReadIn(err) == nil || !strings.Contains(err.Error(), "NOT read") {
				t.Errorf("%d, renderer %q: want the page said not read, got %v", status, renderer, err)
			}
			if setUp.crawl4aiCalls+setUp.firecrawlCalls != 0 {
				t.Errorf("%d, renderer %q: no browser should run (crawl4ai %d, Firecrawl %d)", status, renderer, setUp.crawl4aiCalls, setUp.firecrawlCalls)
			}
		}
	}

	// Our own browser being stopped ends it too, but a page of links the
	// plain fetch was given is kept.
	tooMany := map[string]any{"success": false, "status_code": 429, "html": ""}
	setUp := &ladderSetUp{site: answersStatus(http.StatusForbidden), crawl4aiResult: tooMany, firecrawlData: firecrawlReadTheArticle}
	if _, err := setUp.readers(t).fetchWebPage(context.Background(), WebFetchOptions{URL: ladderTestPageURL}); webPageNotReadIn(err) == nil || setUp.firecrawlCalls != 0 {
		t.Errorf("want the read ended at crawl4ai's 429, got %v (Firecrawl calls %d)", err, setUp.firecrawlCalls)
	}
	setUp = &ladderSetUp{site: servesHTML(pageOfLinksHTML), crawl4aiResult: tooMany, firecrawlData: firecrawlReadTheArticle}
	out, err := setUp.readers(t).fetchWebPage(context.Background(), WebFetchOptions{URL: ladderTestPageURL})
	if err != nil || !strings.Contains(out, "Renderer: plain") || !strings.Contains(out, "crawl4ai was answered HTTP 429") || setUp.firecrawlCalls != 0 {
		t.Errorf("want the plain text kept and the reason said, got %v (Firecrawl calls %d):\n%s", err, setUp.firecrawlCalls, out)
	}
}

var sitesThatTurnGroundingAway = map[string]http.HandlerFunc{
	"403":         answersStatus(http.StatusForbidden),
	"a bot check": servesHTML(botCheckPagesServedInPlaceOfThePage["nature"]),
	"a bot check answered 503": func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		w.Write([]byte("<!DOCTYPE html><html><head><title>Just a moment...</title>"))
	},
}

func TestFirecrawlIsTriedOnASiteThatTurnedUsAwayUnlessProxiesAreOff(t *testing.T) {
	for name, site := range sitesThatTurnGroundingAway {
		for _, renderer := range []string{"", WebFetchRendererFirecrawl} {
			setUp := &ladderSetUp{site: site, firecrawlData: firecrawlReadTheArticle}
			out, err := setUp.readers(t).fetchWebPage(context.Background(), WebFetchOptions{URL: ladderTestPageURL, Renderer: renderer})
			if err != nil || !strings.Contains(out, "Renderer: firecrawl") {
				t.Errorf("%s, renderer %q: want Firecrawl's read, got %v", name, renderer, err)
			}

			setUp = &ladderSetUp{site: site, firecrawlData: firecrawlReadTheArticle}
			readers := setUp.readers(t)
			readers.retryThroughProxiesOff = true
			_, err = readers.fetchWebPage(context.Background(), WebFetchOptions{URL: ladderTestPageURL, Renderer: renderer})
			if webPageNotReadIn(err) == nil || !strings.Contains(err.Error(), "GROUNDING_RETRY_THROUGH_PROXIES") || setUp.firecrawlCalls != 0 {
				t.Errorf("%s, renderer %q, proxies off: want the page left alone, got %v (Firecrawl calls %d)", name, renderer, err, setUp.firecrawlCalls)
			}
		}
	}

	// Off is about sites that turn us away: a page of links still goes.
	setUp := &ladderSetUp{site: servesHTML(pageOfLinksHTML), firecrawlData: firecrawlReadTheArticle}
	readers := setUp.readers(t)
	readers.retryThroughProxiesOff = true
	if _, err := readers.fetchWebPage(context.Background(), WebFetchOptions{URL: ladderTestPageURL}); err != nil || setUp.firecrawlCalls != 1 {
		t.Errorf("want Firecrawl to render a page built by JavaScript, got %v (calls %d)", err, setUp.firecrawlCalls)
	}
}

func TestTheProxySwitchIsReadFromTheEnvironment(t *testing.T) {
	t.Setenv("GROUNDING_RESEARCH_RUN_RECORDS_DIR", "off")
	for value, wantOff := range map[string]bool{"": false, "on": false, "off": true, "OFF": true, "false": true} {
		t.Setenv("GROUNDING_RETRY_THROUGH_PROXIES", value)
		if got := webPageReadersFromConfig().retryThroughProxiesOff; got != wantOff {
			t.Errorf("%q: want off=%v, got %v", value, wantOff, got)
		}
	}
}

func TestABlockPageFirecrawlHandsBackIsNotReadAsThePage(t *testing.T) {
	setUp := &ladderSetUp{site: answersStatus(http.StatusBadGateway), firecrawlData: map[string]any{
		"rawHtml":  articleHTML, // readable text, but the site's status says what it is
		"metadata": map[string]any{"url": ladderTestPageURL, "statusCode": 403, "contentType": "text/html"},
	}}
	readers := setUp.readers(t)
	readers.readLogDirectory = t.TempDir()
	_, err := readers.fetchWebPage(context.Background(), WebFetchOptions{URL: ladderTestPageURL})
	if webPageNotReadIn(err) == nil {
		t.Errorf("want the page said not read, got %v", err)
	}
	if entry := readWebPageReadLog(t, readers.readLogDirectory)[0]; entry.FirecrawlCredits != 1 || entry.Rungs[len(entry.Rungs)-1].Outcome != "blocked" {
		t.Errorf("want the block and its credit logged: %+v", entry)
	}
}

func TestFirecrawlsOwnErrorIsNotTheSitesAnswerAndItsProxiesFollowTheSwitch(t *testing.T) {
	var asked map[string]any
	firecrawl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = nil
		json.NewDecoder(r.Body).Decode(&asked)
		w.WriteHeader(http.StatusUnauthorized) // a wrong key
	}))
	t.Cleanup(firecrawl.Close)
	readers := (&ladderSetUp{site: answersStatus(http.StatusBadGateway)}).readers(t)
	for _, basicOnly := range []bool{false, true} {
		readers.firecrawl = backends.NewFirecrawl(backends.NewClient(), "wrong").WithBaseURLForTests(firecrawl.URL)
		if basicOnly {
			readers.firecrawl.WithBasicProxiesOnly()
		}
		_, err := readers.fetchWebPage(context.Background(), WebFetchOptions{URL: ladderTestPageURL})
		if err == nil || strings.Contains(err.Error(), "the site stopped the read") {
			t.Errorf("Firecrawl refusing our key is not the site stopping us, got %v", err)
		}
		if proxy, set := asked["proxy"]; set != basicOnly || (set && proxy != "basic") {
			t.Errorf("basic only %v: asked Firecrawl with proxy %v", basicOnly, asked["proxy"])
		}
	}
}

func TestAResearchRunListsThePagesItCouldNotOpen(t *testing.T) {
	ledger := NewResearchLedger(time.Now())
	ledger.Record("search_catalogue", ResearchLedgerEntry{
		URL: ladderTestPageURL, DOI: "10.1000/shut", Title: "A shut paper", OpenAccessURL: "https://repository.example.org/open.pdf",
	})
	ctx := WithResearchLedger(context.Background(), ledger)
	turningAway := (&ladderSetUp{site: answersStatus(http.StatusForbidden)}).readers(t)
	for range 2 {
		if _, err := turningAway.fetchWebPage(ctx, WebFetchOptions{URL: ladderTestPageURL}); err == nil {
			t.Fatal("want an error")
		}
	}

	// As the Claude Code runner gets it: through the snapshot file.
	path := filepath.Join(t.TempDir(), "ledger.json")
	if err := ledger.WriteSnapshotFile(path); err != nil {
		t.Fatal(err)
	}
	handedBack, err := ReadResearchLedgerSnapshotFile(path)
	if err != nil {
		t.Fatal(err)
	}
	unopenedPages := handedBack.UnopenedPages()
	if len(unopenedPages) != 1 {
		t.Fatalf("want the page listed once, got %+v", unopenedPages)
	}
	out := renderResearchBackbrief("a question", VerifiedResearchBackbrief{}, ResearchRunBudget{UnopenedPages: unopenedPages})
	for _, want := range []string{
		"Pages that could not be opened: 1",
		`- "A shut paper" · doi:10.1000/shut · ` + ladderTestPageURL + ` · open access: https://repository.example.org/open.pdf (the plain fetch was answered HTTP 403; crawl4ai is not set up here; Firecrawl is not set up here)`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("want %q:\n%s", want, out)
		}
	}

	// A page the site serves later in the run is no longer listed.
	serving := (&ladderSetUp{site: servesHTML(articleHTML)}).readers(t)
	if _, err := serving.fetchWebPage(ctx, WebFetchOptions{URL: ladderTestPageURL}); err != nil {
		t.Fatal(err)
	}
	if left := ledger.UnopenedPages(); len(left) != 0 {
		t.Errorf("a page since read is still listed: %+v", left)
	}
	if out := renderResearchBackbrief("a question", VerifiedResearchBackbrief{}, ResearchRunBudget{}); strings.Contains(out, "could not be opened") {
		t.Errorf("a run that opened everything should not mention them:\n%s", out)
	}
}
