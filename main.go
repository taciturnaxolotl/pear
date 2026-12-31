package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"io/fs"
	"mime"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/joho/godotenv"

	"tangled.org/dunkirk.sh/pear/internal/cache"
	"tangled.org/dunkirk.sh/pear/internal/cooklang"
	"tangled.org/dunkirk.sh/pear/internal/extract"
	"tangled.org/dunkirk.sh/pear/internal/models"
	"tangled.org/dunkirk.sh/pear/ui"
)

var gitHash = "dev"

func main() {
	godotenv.Load()
	port := flag.Int("port", 3000, "port to listen on")
	dbPath := flag.String("db", "pear.db", "path to SQLite database")
	baseURL := flag.String("base-url", "", "base URL of this service")
	flag.Parse()

	if *baseURL == "" {
		*baseURL = os.Getenv("BASE_URL")
	}
	if *baseURL == "" {
		*baseURL = fmt.Sprintf("http://localhost:%d", *port)
	}

	c, err := cache.New(*dbPath)
	if err != nil {
		log.Fatalf("opening cache: %v", err)
	}
	defer c.Close()

	tmpl, err := parseTemplates()
	if err != nil {
		log.Fatalf("parsing templates: %v", err)
	}

	srv := &Server{
		pipeline:  extract.NewPipeline().Extract,
		cache:     c,
		templates: tmpl,
		baseURL:   *baseURL,
		gitHash:   gitHash,
	}
	srv.jobs = newJobs(srv.extract)

	// Go's builtin table has no .m4a entry, so slim images would serve the timer
	// sounds as application/octet-stream and browsers refuse to play them.
	if err := mime.AddExtensionType(".m4a", "audio/mp4"); err != nil {
		log.Fatalf("failed to register m4a mime type: %v", err)
	}

	addr := fmt.Sprintf(":%d", *port)
	log.Printf("http://localhost:%d", *port)
	if err := http.ListenAndServe(addr, srv.routes()); err != nil {
		log.Fatal(err)
	}
}

func parseTemplates() (*template.Template, error) {
	return template.New("").Funcs(template.FuncMap{
		"fmtDuration":      models.FormatDuration,
		"cleanSource":      cleanSource,
		"groupIngredients": groupIngredients,
		"trimProto":        func(s string) string { return strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://") },
		"shortHash":        func(s string) string { return s[:min(len(s), 7)] },
	}).ParseFS(ui.Templates, "templates/*.html")
}

func (s *Server) routes() http.Handler {
	staticContent, err := fs.Sub(ui.Static, "static")
	if err != nil {
		log.Fatalf("failed to get static fs: %v", err)
	}

	r := chi.NewRouter()
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.CleanPath)

	r.Get("/", s.handleIndex)
	r.Get("/health", s.handleHealth)
	r.Get("/cook", s.handleCookView)
	r.Get("/export.cook", s.handleCookExport)
	r.Get("/recipe", s.handleRecipeQuery)
	r.Get("/userscript", s.handleUserscript)
	r.Get("/status", s.handleStatus)
	r.Get("/flagged", s.handleFlagged)
	r.Get("/flag", s.handleFlag)
	r.Get("/*", s.handleRecipePath)
	r.Handle("/static/*", http.StripPrefix("/static/", http.FileServer(http.FS(staticContent))))
	return r
}

type Server struct {
	pipeline  func(ctx context.Context, url string) *extract.Result
	jobs      *jobs
	cache     *cache.Cache
	templates *template.Template
	baseURL   string
	gitHash   string
}

type indexRecentRecipe struct {
	Name      string
	ImageURL  string
	SourceURL string
	Domain    string
}

// render buffers the page so a template error becomes a clean 500, not half a page.
func (s *Server) render(w http.ResponseWriter, status int, name string, data any) {
	var buf bytes.Buffer
	if err := s.templates.ExecuteTemplate(&buf, name, data); err != nil {
		log.Printf("render %s: %v", name, err)
		http.Error(w, "something went wrong rendering this page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	buf.WriteTo(w)
}

// pagePath is where pear shows the page at target. Browsers read "//host", and variants
// with backslashes or control characters, as another site, so none may lead the path.
func pagePath(target string) string {
	for {
		trimmed := strings.TrimLeftFunc(target, func(r rune) bool { return r <= ' ' || r == '/' || r == '\\' })
		trimmed = strings.TrimPrefix(strings.TrimPrefix(trimmed, "https://"), "http://")
		if trimmed == target {
			return "/" + target
		}
		target = trimmed
	}
}

// redirectToPage escapes what browsers treat as a slash or drop, since http.Redirect
// resolves "x/../" and could otherwise bring one to the front of the path.
func redirectToPage(w http.ResponseWriter, r *http.Request, target string, status int) {
	var location strings.Builder
	for _, c := range []byte(pagePath(target)) {
		if c <= ' ' || c == '\\' || c == 0x7F {
			fmt.Fprintf(&location, "%%%02X", c)
		} else {
			location.WriteByte(c)
		}
	}
	http.Redirect(w, r, location.String(), status)
}

// handleHealth leaves out FlareSolverr and recipe sites, whose outages aren't pear's.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if err := s.cache.Check(ctx); err != nil {
		log.Printf("health: %v", err)
		http.Error(w, "can't read the recipe database", http.StatusServiceUnavailable)
		return
	}
	fmt.Fprintln(w, "ok")
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	targetURL := r.URL.Query().Get("url")
	if targetURL != "" {
		redirectToPage(w, r, targetURL, http.StatusFound)
		return
	}

	var recentRecipes []indexRecentRecipe
	cached, err := s.cache.Recent(6)
	if err != nil {
		log.Printf("cache recent error: %v", err)
	}
	for _, cr := range cached {
		var recipe models.Recipe
		if err := json.Unmarshal(cr.Recipe, &recipe); err != nil {
			continue
		}
		recentRecipes = append(recentRecipes, indexRecentRecipe{
			Name:      recipe.Name,
			ImageURL:  recipe.ImageURL,
			SourceURL: cr.URL,
			Domain:    recipe.SourceDomain,
		})
	}

	data := map[string]interface{}{
		"GitHash":  s.gitHash,
		"BaseURL":  s.baseURL,
		"Recent":   recentRecipes,
	}
	s.render(w, http.StatusOK, "index_page", data)
}

func (s *Server) handleRecipeQuery(w http.ResponseWriter, r *http.Request) {
	targetURL := r.URL.Query().Get("url")
	if targetURL == "" {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}
	redirectToPage(w, r, targetURL, http.StatusMovedPermanently)
}

func (s *Server) handleRecipePath(w http.ResponseWriter, r *http.Request) {
	path := pagePath(r.URL.Path)
	if path == "/" {
		http.Redirect(w, r, "/", http.StatusFound)
		return
	}

	targetURL := "https://" + path[1:]

	// Handle ?unflag query param
	if r.URL.Query().Has("unflag") {
		s.cache.Unflag(targetURL)
		redirectToPage(w, r, path, http.StatusSeeOther)
		return
	}

	// Handle ?refresh query param — clear cache and re-extract
	if r.URL.Query().Has("refresh") {
		s.cache.Invalidate(targetURL)
		s.jobs.forget(targetURL)
		// Redirect to same path without query params to avoid loop
		redirectToPage(w, r, path, http.StatusSeeOther)
		return
	}

	if recipe := s.cached(targetURL); recipe != nil {
		s.renderRecipe(w, recipe, targetURL)
		return
	}

	j := s.jobs.start(targetURL)
	switch {
	case !j.finished():
		s.render(w, http.StatusOK, "loading_page", map[string]interface{}{
			"TargetURL": targetURL,
			"GitHash":   s.gitHash,
			"BaseURL":   s.baseURL,
		})
	case j.err != nil:
		s.renderError(w, j.err.Error(), targetURL)
	default:
		s.renderRecipe(w, j.recipe, targetURL)
	}
}

// extract saves what it finds. A failed save only means fetching again later.
func (s *Server) extract(ctx context.Context, targetURL string) (*models.Recipe, error) {
	result := s.pipeline(ctx, targetURL)
	if result.Error != nil {
		return nil, result.Error
	}
	if err := s.cache.Set(targetURL, result.Recipe); err != nil {
		log.Printf("cache write error: %v", err)
	}
	return result.Recipe, nil
}

// cached returns the saved recipe, or nil.
func (s *Server) cached(targetURL string) *models.Recipe {
	recipe, err := s.cache.Get(targetURL)
	if err != nil {
		log.Printf("cache read error: %v", err)
	}
	return recipe
}

// recipeFor returns the saved recipe, or waits for it to be extracted.
func (s *Server) recipeFor(ctx context.Context, targetURL string) (*models.Recipe, error) {
	if recipe := s.cached(targetURL); recipe != nil {
		return recipe, nil
	}
	return s.jobs.start(targetURL).wait(ctx)
}

func (s *Server) handleUserscript(w http.ResponseWriter, r *http.Request) {
	data := map[string]interface{}{
		"GitHash": s.gitHash,
		"BaseURL": s.baseURL,
	}
	s.render(w, http.StatusOK, "userscript_page", data)
}

func writeStatus(w http.ResponseWriter, ready bool, errMsg string) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct {
		Ready bool   `json:"ready"`
		Error string `json:"error,omitempty"`
	}{ready, errMsg})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	targetURL := r.URL.Query().Get("url")
	if targetURL == "" {
		writeStatus(w, false, "missing url")
		return
	}

	if s.cached(targetURL) != nil {
		writeStatus(w, true, "")
		return
	}

	j := s.jobs.get(targetURL)
	switch {
	case j == nil:
		writeStatus(w, false, "extraction not started")
	case !j.finished():
		writeStatus(w, false, "")
	case j.err != nil:
		writeStatus(w, false, j.err.Error())
	default:
		writeStatus(w, true, "")
	}
}

func cookFilename(recipe *models.Recipe) string {
	return strings.ReplaceAll(recipe.Name, " ", "-") + ".cook"
}

func (s *Server) renderRecipe(w http.ResponseWriter, recipe *models.Recipe, targetURL string) {
	data := map[string]interface{}{
		"Recipe":     recipe,
		"Steps":      renderSteps(recipe),
		"TargetURL": targetURL,
		"Filename":   cookFilename(recipe),
		"GitHash":    s.gitHash,
		"BaseURL":    s.baseURL,
		"IsFlagged":  s.cache.IsFlagged(targetURL),
	}
	s.render(w, http.StatusOK, "recipe_page", data)
}

// cookTarget returns the page asked for, or "" if there is none.
func cookTarget(r *http.Request) string {
	target := r.URL.Query().Get("url")
	if target == "" || strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		return target
	}
	return "https://" + target
}

func (s *Server) handleCookView(w http.ResponseWriter, r *http.Request) {
	targetURL := cookTarget(r)
	if targetURL == "" {
		http.Error(w, "missing url parameter", http.StatusBadRequest)
		return
	}

	recipe, err := s.recipeFor(r.Context(), targetURL)
	if err != nil {
		s.renderError(w, err.Error(), targetURL)
		return
	}

	data := map[string]interface{}{
		"Recipe":     recipe,
		"TargetURL":  targetURL,
		"CookFile":   cooklang.Export(recipe),
		"CookHTML":   cooklang.HighlightExport(recipe),
		"Filename":   cookFilename(recipe),
		"GitHash":    s.gitHash,
		"BaseURL":   s.baseURL,
	}
	s.render(w, http.StatusOK, "cook_page", data)
}

func (s *Server) handleCookExport(w http.ResponseWriter, r *http.Request) {
	targetURL := cookTarget(r)
	if targetURL == "" {
		http.Error(w, "missing url parameter", http.StatusBadRequest)
		return
	}

	recipe, err := s.recipeFor(r.Context(), targetURL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	cook := cooklang.Export(recipe)

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": cookFilename(recipe)}))
	w.Write([]byte(cook))
}

func (s *Server) handleFlag(w http.ResponseWriter, r *http.Request) {
	targetURL := r.URL.Query().Get("url")
	if targetURL == "" {
		targetURL = r.FormValue("url")
	}
	if targetURL == "" {
		http.Error(w, "missing url", http.StatusBadRequest)
		return
	}

	recipe := s.cached(targetURL)
	if recipe == nil {
		http.Error(w, "recipe not found", http.StatusNotFound)
		return
	}

	if err := s.cache.Flag(targetURL, recipe); err != nil {
		log.Printf("flag error: %v", err)
		http.Error(w, "flag failed", http.StatusInternalServerError)
		return
	}

	data := map[string]interface{}{
		"SourceURL": targetURL,
		"GitHash":   s.gitHash,
		"BaseURL":   s.baseURL,
	}
	s.render(w, http.StatusOK, "flag_page", data)
}

func (s *Server) handleFlagged(w http.ResponseWriter, r *http.Request) {
	flagged, err := s.cache.ListFlagged()
	if err != nil {
		log.Printf("list flagged error: %v", err)
	}

	var recipes []indexRecentRecipe
	for _, cr := range flagged {
		var recipe models.Recipe
		if err := json.Unmarshal(cr.Recipe, &recipe); err != nil {
			continue
		}
		recipes = append(recipes, indexRecentRecipe{
			Name:      recipe.Name,
			ImageURL:  recipe.ImageURL,
			SourceURL: cr.URL,
			Domain:    recipe.SourceDomain,
		})
	}

	data := map[string]interface{}{
		"GitHash":  s.gitHash,
		"BaseURL":  s.baseURL,
		"Flagged":  recipes,
	}
	s.render(w, http.StatusOK, "flagged_page", data)
}

func (s *Server) renderError(w http.ResponseWriter, errMsg, sourceURL string) {
	data := map[string]interface{}{
		"Error":     errMsg,
		"SourceURL": sourceURL,
		"BaseURL":   s.baseURL,
		"GitHash":   s.gitHash,
	}
	s.render(w, http.StatusBadGateway, "error_page", data)
}

func cleanSource(rawURL string) map[string]string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return map[string]string{"host": rawURL, "path": ""}
	}
	host := strings.TrimPrefix(u.Host, "www.")
	path := u.Path
	if path == "/" {
		path = ""
	}
	if len(path) > 35 {
		path = path[:32] + "…"
	}
	return map[string]string{"host": host, "path": path}
}

func renderSteps(r *models.Recipe) []template.HTML {
	annotate := cooklang.NewIndex(r).Annotate
	if r.Language != "" && r.Language != "en" && !strings.HasPrefix(r.Language, "en-") {
		annotate = func(text string) string { return cooklang.AnnotateTimersOnly(text, r.Language) }
	}
	steps := make([]template.HTML, len(r.Instructions))
	for i, step := range r.Instructions {
		steps[i] = cooklang.ParseAndRender(annotate(step.Text))
	}
	return steps
}

func groupIngredients(ings []models.Ingredient) []ingredientGroup {
	var groups []ingredientGroup
	var current *ingredientGroup
	for i, ing := range ings {
		if current == nil || ing.Group != current.Name {
			groups = append(groups, ingredientGroup{Name: ing.Group, StartIdx: i})
			current = &groups[len(groups)-1]
		}
		current.Items = append(current.Items, ing)
	}
	return groups
}

type ingredientGroup struct {
	Name     string
	Items    []models.Ingredient
	StartIdx int
}
