// Package mealie reads recipes from a Mealie server (https://mealie.io) for the "Import from Mealie" feature.
//
// It only ever reads, and only ever talks to the one address the operator configured: the recipe names and ids it
// is given are checked before they go into a request path, so nothing a person types can point it elsewhere. The
// token is sent to that address alone (redirects are not followed, so a sign-in page cannot be handed the token).
package mealie

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Errors a caller can tell apart; everything else is Unreachable.
var (
	ErrNotFound    = errors.New("that recipe was not found in Mealie")
	ErrRefused     = errors.New("Mealie did not accept the access token")
	ErrUnreachable = errors.New("Mealie could not be reached")
)

const (
	// MaxResults is how many recipes a search lists.
	MaxResults = 20
	// maxJSON bounds what is read of any reply (a recipe with a long method is still well under this).
	maxJSON = 4 << 20
	// MaxImage bounds a picture passed on to the browser.
	MaxImage = 2 << 20
	// MaxIngredients bounds the lines of one recipe.
	MaxIngredients = 150
	maxLine        = 500
)

var (
	slugRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,200}$`)
	idRe   = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// Client is a connection to one Mealie server.
type Client struct {
	base  string
	token string
	http  *http.Client

	mu    sync.Mutex
	group string // the group Mealie puts in recipe addresses, asked for once
}

// New checks the address (http or https, a host, nothing else) and returns the client.
func New(base, token string) (*Client, error) {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("MEALIE_URL must be an http or https address, like https://mealie.example.com")
	}
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("MEALIE_TOKEN is empty")
	}
	return &Client{
		base:  base,
		token: strings.TrimSpace(token),
		http: &http.Client{
			Timeout:       15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// Recipe is one search result.
type Recipe struct {
	ID    string `json:"id"`
	Slug  string `json:"slug"`
	Name  string `json:"name"`
	Time  string `json:"time,omitempty"`
	Image bool   `json:"image"`
}

// Detail is a recipe with what it needs to be bought.
type Detail struct {
	ID          string   `json:"id"`
	Slug        string   `json:"slug"`
	Name        string   `json:"name"`
	URL         string   `json:"url"`
	Servings    float64  `json:"servings,omitempty"`
	Image       bool     `json:"image"`
	Ingredients []string `json:"ingredients"`
}

// get fetches a path under the server and returns the body, mapping the ways it can go wrong.
func (c *Client) get(ctx context.Context, path string, max int64) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return nil, nil, ErrUnreachable
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, ErrUnreachable
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, nil, ErrNotFound
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, nil, ErrRefused
	case resp.StatusCode != http.StatusOK:
		// A redirect (to a sign-in page, say) lands here too: it is not Mealie answering.
		return nil, nil, ErrUnreachable
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil || int64(len(b)) > max {
		return nil, nil, ErrUnreachable
	}
	return b, resp.Header, nil
}

// Search lists the recipes matching the words, best first.
func (c *Client) Search(ctx context.Context, q string) ([]Recipe, error) {
	q = strings.TrimSpace(q)
	if len(q) > 200 {
		q = q[:200]
	}
	v := url.Values{"search": {q}, "perPage": {fmt.Sprint(MaxResults)}, "page": {"1"}}
	b, _, err := c.get(ctx, "/api/recipes?"+v.Encode(), maxJSON)
	if err != nil {
		return nil, err
	}
	var in struct {
		Items []struct {
			ID    string `json:"id"`
			Slug  string `json:"slug"`
			Name  string `json:"name"`
			Image string `json:"image"`
			Time  string `json:"totalTime"`
		} `json:"items"`
	}
	if json.Unmarshal(b, &in) != nil {
		return nil, ErrUnreachable
	}
	out := make([]Recipe, 0, len(in.Items))
	for _, it := range in.Items {
		// A recipe whose id or slug is not what Mealie makes cannot be fetched later, so it is not offered.
		if !idRe.MatchString(it.ID) || !slugRe.MatchString(it.Slug) || strings.TrimSpace(it.Name) == "" {
			continue
		}
		out = append(out, Recipe{ID: it.ID, Slug: it.Slug, Name: clip(it.Name), Time: clip(it.Time), Image: it.Image != ""})
	}
	return out, nil
}

// Get is one recipe: its name, the address of its page in Mealie, and its ingredient lines as Mealie shows them.
func (c *Client) Get(ctx context.Context, slug string) (Detail, error) {
	if !slugRe.MatchString(slug) {
		return Detail{}, ErrNotFound
	}
	b, _, err := c.get(ctx, "/api/recipes/"+slug, maxJSON)
	if err != nil {
		return Detail{}, err
	}
	var in struct {
		ID          string  `json:"id"`
		Slug        string  `json:"slug"`
		Name        string  `json:"name"`
		Image       string  `json:"image"`
		Servings    float64 `json:"recipeServings"`
		Ingredients []struct {
			Display string `json:"display"`
			Note    string `json:"note"`
		} `json:"recipeIngredient"`
	}
	if json.Unmarshal(b, &in) != nil || !idRe.MatchString(in.ID) || !slugRe.MatchString(in.Slug) {
		return Detail{}, ErrUnreachable
	}
	group, err := c.groupSlug(ctx)
	if err != nil {
		return Detail{}, err
	}
	d := Detail{ID: in.ID, Slug: in.Slug, Name: clip(in.Name), Servings: in.Servings, Image: in.Image != "", Ingredients: []string{},
		URL: c.base + "/g/" + url.PathEscape(group) + "/r/" + in.Slug}
	for _, ing := range in.Ingredients {
		line := strings.TrimSpace(ing.Display)
		if line == "" {
			line = strings.TrimSpace(ing.Note) // an unparsed line keeps its words in the note
		}
		if line == "" {
			continue // a section heading, or an empty row
		}
		if len(d.Ingredients) == MaxIngredients {
			break
		}
		d.Ingredients = append(d.Ingredients, clip(line))
	}
	return d, nil
}

// groupSlug is the group Mealie puts in the address of a recipe's page, asked for once.
func (c *Client) groupSlug(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.group != "" {
		return c.group, nil
	}
	b, _, err := c.get(ctx, "/api/users/self", maxJSON)
	if err != nil {
		return "", err
	}
	var u struct {
		GroupSlug string `json:"groupSlug"`
	}
	if json.Unmarshal(b, &u) != nil || !slugRe.MatchString(u.GroupSlug) {
		return "", ErrUnreachable
	}
	c.group = u.GroupSlug
	return c.group, nil
}

// Image is the small picture of a recipe, and its type.
func (c *Client) Image(ctx context.Context, id string) ([]byte, string, error) {
	if !idRe.MatchString(id) {
		return nil, "", ErrNotFound
	}
	b, h, err := c.get(ctx, "/api/media/recipes/"+id+"/images/min-original.webp", MaxImage)
	if err != nil {
		return nil, "", err
	}
	// Only a real picture is passed on: whatever else the address returned is not served from this site.
	if ct := h.Get("Content-Type"); ct != "image/webp" {
		return nil, "", ErrNotFound
	}
	return b, "image/webp", nil
}

func clip(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > maxLine {
		return string(r[:maxLine])
	}
	return s
}
