package extract

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"tangled.org/dunkirk.sh/pear/internal/extract/generic"
	"tangled.org/dunkirk.sh/pear/internal/extract/hrecipe"
	"tangled.org/dunkirk.sh/pear/internal/extract/marmiton"
	"tangled.org/dunkirk.sh/pear/internal/extract/schema"
	"tangled.org/dunkirk.sh/pear/internal/extract/wprm"
	"tangled.org/dunkirk.sh/pear/internal/models"

	"golang.org/x/net/html"
)

var htmlLangRe = regexp.MustCompile(`(?i)<html[^>]*\blang=["']([a-zA-Z-]+)`)

// maxPageBytes is well above real recipe pages, which reach about 1.5 MB. Reading time
// grows with size, so this also bounds what a hostile page can cost.
const maxPageBytes = 4 << 20

var errPageTooLarge = fmt.Errorf("page is larger than %d MB", maxPageBytes>>20)

// readLimited fails on an oversized body, since cutting it short could drop steps.
func readLimited(r io.Reader, limit int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, errPageTooLarge
	}
	return body, nil
}

type Pipeline struct {
	client         *http.Client
	flareSolverURL string
	checkHost      func(ctx context.Context, url string) error
}

func NewPipeline() *Pipeline {
	return &Pipeline{
		client:    publicClient(15 * time.Second),
		checkHost: checkPublicHost,
		flareSolverURL: func() string {
		v := os.Getenv("FLARESOLVERR_URL")
		if v == "0" || v == "" {
			return ""
		}
		if v == "1" {
			return "http://localhost:8191/v1"
		}
		return v
	}(),
	}
}

type Result struct {
	Recipe *models.Recipe
	Error  error
}

// extractors run in order of how much their source can be trusted. They share one parsed
// page, so they must not change it.
var extractors = []func(*html.Node) (*models.Recipe, bool){
	marmiton.Extract,
	wprm.Extract,
	schema.Extract,
	schema.ExtractMicrodata,
	hrecipe.Extract,
	generic.Extract,
}

// Extract leaves the overall time limit to ctx.
func (p *Pipeline) Extract(ctx context.Context, targetURL string) *Result {
	body, err := p.fetch(ctx, targetURL)
	if err != nil {
		if p.flareSolverURL != "" && !errors.Is(err, errPageTooLarge) && !errors.Is(err, errPrivateAddress) {
			flareBody, flareErr := p.fetchViaFlareSolver(ctx, targetURL)
			if flareErr != nil {
				return &Result{Error: fmt.Errorf("fetching page: %w (flaresolverr: %w)", err, flareErr)}
			}
			body = flareBody
		} else {
			return &Result{Error: fmt.Errorf("fetching page: %w", err)}
		}
	}

	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		return &Result{Error: fmt.Errorf("reading page: %w", err)}
	}
	lang := detectLanguage(body)

	var fallback *models.Recipe
	for _, extract := range extractors {
		r, ok := extract(doc)
		if !ok || r == nil {
			continue
		}
		r.SourceURL = targetURL
		r.SourceDomain = domainOf(targetURL)
		r.Language = lang
		r.Normalize()
		if len(r.Instructions) > 0 {
			return &Result{Recipe: r}
		}
		if fallback == nil {
			fallback = r
		}
	}
	if fallback != nil {
		return &Result{Recipe: fallback}
	}

	return &Result{Error: fmt.Errorf("no recipe found on page - tried JSON-LD, microdata, and h-recipe extraction")}
}

func (p *Pipeline) fetch(ctx context.Context, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return "", err
	}

	req.Header.Set("User-Agent", "Pare/1.0 (recipe extractor; like a read-it-later service)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml")

	resp, err := p.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	body, err := readLimited(resp.Body, maxPageBytes)
	if err != nil {
		return "", err
	}

	return string(body), nil
}

func (p *Pipeline) fetchViaFlareSolver(ctx context.Context, targetURL string) (string, error) {
	if err := p.checkHost(ctx, targetURL); err != nil {
		return "", err
	}
	reqBody, _ := json.Marshal(map[string]any{
		"cmd":        "request.get",
		"url":        targetURL,
		"maxTimeout": 60000,
	})

	req, err := http.NewRequestWithContext(ctx, "POST", p.flareSolverURL, bytes.NewReader(reqBody))
	if err != nil {
		return "", fmt.Errorf("creating flaresolverr request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("flaresolverr request: %w", err)
	}
	defer resp.Body.Close()

	// The page arrives inside JSON, where escaping can triple its size.
	body, err := readLimited(resp.Body, 3*maxPageBytes)
	if err != nil {
		return "", fmt.Errorf("reading flaresolverr response: %w", err)
	}

	var result struct {
		Status   string `json:"status"`
		Message  string `json:"message"`
		Solution struct {
			URL      string `json:"url"`
			Response string `json:"response"`
		} `json:"solution"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return "", fmt.Errorf("parsing flaresolverr response: %w", err)
	}

	if result.Status != "ok" {
		return "", fmt.Errorf("flaresolverr: %s", result.Message)
	}

	if err := p.checkHost(ctx, result.Solution.URL); err != nil {
		return "", err
	}
	if len(result.Solution.Response) > maxPageBytes {
		return "", errPageTooLarge
	}

	return result.Solution.Response, nil
}

func detectLanguage(body string) string {
	if m := htmlLangRe.FindStringSubmatch(body); len(m) >= 2 {
		return strings.ToLower(m[1])
	}
	return ""
}

func domainOf(url string) string {
	parts := strings.SplitAfter(url, "://")
	if len(parts) < 2 {
		return url
	}
	host := strings.Split(parts[1], "/")[0]
	return host
}
