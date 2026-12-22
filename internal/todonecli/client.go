// Package todonecli is the `todone` command-line tool: a client of the public API (/api/v1) and nothing else.
//
// It is written against the OpenAPI file and plain HTTP only. It imports nothing from the server (a test checks that),
// so if it works, so does anyone else's script; and it doubles as a smoke test to run against a server after deploying it.
package todonecli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// APIError is an error the server answered in its one error shape.
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s (%d %s)", e.Message, e.Status, e.Code)
}

// Client calls the API with one key. The key is only ever sent, never printed.
type Client struct {
	BaseURL string
	Key     string
	HTTP    *http.Client
	// Sleep waits when the server says to slow down (a test replaces it).
	Sleep func(time.Duration)
	// MaxRetries is how many times a request the server refused with 429 is tried again.
	MaxRetries int
	// Used records the operations called, as "GET /api/v1/tasks/{id}", so a run can be checked against the spec.
	Used map[string]bool
}

// New makes a client for a server's address (like https://todone.example.org) and a key.
func New(baseURL, key string) *Client {
	return &Client{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		Key:        key,
		HTTP:       &http.Client{Timeout: 30 * time.Second},
		Sleep:      time.Sleep,
		MaxRetries: 3,
		Used:       map[string]bool{},
	}
}

// RawBody is a request body sent as it is (a file's bytes) instead of as JSON.
type RawBody struct {
	Bytes []byte
	Type  string
}

// Do calls an operation: its method and path template ("/api/v1/tasks/{id}"), the values for the {…} in order, and a
// body (nil for none). A JSON reply is decoded into out (nil to ignore it). The response headers are returned.
func (c *Client) Do(ctx context.Context, method, template string, args []string, body, out any, hdr ...string) (http.Header, error) {
	used := template
	if i := strings.Index(used, "?"); i >= 0 {
		used = used[:i]
	}
	c.Used[method+" "+used] = true
	path := template
	for _, a := range args {
		i := strings.Index(path, "{")
		j := strings.Index(path, "}")
		if i < 0 || j < i {
			return nil, fmt.Errorf("too many values for %s", template)
		}
		path = path[:i] + url.PathEscape(a) + path[j+1:]
	}
	var payload []byte
	ctype := "application/json"
	if raw, ok := body.(RawBody); ok {
		payload, ctype = raw.Bytes, raw.Type
	} else if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return nil, err
		}
	}
	for attempt := 0; ; attempt++ {
		var rd io.Reader
		if payload != nil {
			rd = bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.Key)
		req.Header.Set("Accept", "application/json")
		if payload != nil {
			req.Header.Set("Content-Type", ctype)
		}
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		res, err := c.HTTP.Do(req)
		if err != nil {
			return nil, err
		}
		data, _ := io.ReadAll(io.LimitReader(res.Body, 16<<20))
		res.Body.Close()
		if res.StatusCode == http.StatusTooManyRequests && attempt < c.MaxRetries {
			wait, _ := strconv.Atoi(res.Header.Get("Retry-After"))
			c.Sleep(time.Duration(max(wait, 1)) * time.Second)
			continue
		}
		if res.StatusCode >= 400 {
			return res.Header, apiError(res.StatusCode, data)
		}
		if out != nil && len(bytes.TrimSpace(data)) > 0 {
			if err := json.Unmarshal(data, out); err != nil {
				return res.Header, fmt.Errorf("the server's answer was not what the API describes: %w", err)
			}
		}
		return res.Header, nil
	}
}

func apiError(status int, data []byte) error {
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &env) == nil && env.Error.Code != "" {
		return &APIError{Status: status, Code: env.Error.Code, Message: env.Error.Message}
	}
	return &APIError{Status: status, Code: "unknown", Message: strings.TrimSpace(string(data))}
}

// IsCode reports whether err is the API's error with this code.
func IsCode(err error, code string) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Code == code
}

// ---- what the API sends (only the parts the tool uses) ----

type Me struct {
	ID          string   `json:"id"`
	Username    string   `json:"username"`
	DisplayName string   `json:"displayName"`
	Scopes      []string `json:"scopes"`
}

type List struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	Shared bool   `json:"shared"`
}

type Task struct {
	ID        string  `json:"id"`
	ListID    string  `json:"listId"`
	ParentID  *string `json:"parentId"`
	Title     string  `json:"title"`
	Notes     string  `json:"notes"`
	Completed bool    `json:"completed"`
	Important bool    `json:"important"`
	Due       *string `json:"due"`
	Assignee  *string `json:"assignee"`
	ETag      string  `json:"etag"`
	Deleted   bool    `json:"deleted"`
}

type Reminder struct {
	ID       string  `json:"id"`
	TaskID   string  `json:"taskId"`
	RemindAt *string `json:"remindAt"`
}

type Changes struct {
	Lists   []List   `json:"lists"`
	Tasks   []Task   `json:"tasks"`
	Removed []string `json:"removed"`
	Cursor  string   `json:"cursor"`
}

type Attachment struct {
	ID       string `json:"id"`
	TaskID   string `json:"taskId"`
	Name     string `json:"name"`
	Mime     string `json:"mime"`
	Size     int64  `json:"size"`
	Rotation int    `json:"rotation"`
	AddedBy  string `json:"addedBy"`
}

// ---- calls ----

func (c *Client) Me(ctx context.Context) (Me, error) {
	var m Me
	_, err := c.Do(ctx, "GET", "/api/v1/me", nil, nil, &m)
	return m, err
}

func (c *Client) Lists(ctx context.Context) ([]List, error) {
	var out struct {
		Lists []List `json:"lists"`
	}
	_, err := c.Do(ctx, "GET", "/api/v1/lists", nil, nil, &out)
	return out.Lists, err
}

// TaskQuery narrows Tasks; empty fields mean any.
type TaskQuery struct {
	Done      string // "true", "false" or ""
	DueBefore string
	DueAfter  string
	Assignee  string
	Q         string
	Parent    string
}

// Tasks reads every page of a list's tasks.
func (c *Client) Tasks(ctx context.Context, listID string, q TaskQuery) ([]Task, error) {
	var all []Task
	cursor := ""
	for {
		v := url.Values{"limit": {"200"}}
		for k, val := range map[string]string{"done": q.Done, "due_before": q.DueBefore, "due_after": q.DueAfter, "assignee": q.Assignee, "q": q.Q, "parent": q.Parent, "cursor": cursor} {
			if val != "" {
				v.Set(k, val)
			}
		}
		var page struct {
			Tasks []Task  `json:"tasks"`
			Next  *string `json:"next"`
		}
		if _, err := c.Do(ctx, "GET", "/api/v1/lists/{id}/tasks?"+v.Encode(), []string{listID}, nil, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Tasks...)
		if page.Next == nil {
			return all, nil
		}
		cursor = *page.Next
	}
}

// AllTasks reads every page of the tasks in every list the key may use.
func (c *Client) AllTasks(ctx context.Context, q TaskQuery) ([]Task, error) {
	var all []Task
	cursor := ""
	for {
		v := url.Values{"limit": {"200"}}
		for k, val := range map[string]string{"done": q.Done, "due_before": q.DueBefore, "due_after": q.DueAfter, "assignee": q.Assignee, "q": q.Q, "cursor": cursor} {
			if val != "" {
				v.Set(k, val)
			}
		}
		var page struct {
			Tasks []Task  `json:"tasks"`
			Next  *string `json:"next"`
		}
		if _, err := c.Do(ctx, "GET", "/api/v1/tasks?"+v.Encode(), nil, nil, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Tasks...)
		if page.Next == nil {
			return all, nil
		}
		cursor = *page.Next
	}
}

// Trash is what has been deleted and can still be restored.
type Trash struct {
	Lists []List `json:"lists"`
	Tasks []Task `json:"tasks"`
}

func (c *Client) Trash(ctx context.Context) (Trash, error) {
	var t Trash
	_, err := c.Do(ctx, "GET", "/api/v1/trash", nil, nil, &t)
	return t, err
}

func (c *Client) RestoreTask(ctx context.Context, id string) (Task, error) {
	var t Task
	_, err := c.Do(ctx, "POST", "/api/v1/tasks/{id}/restore", []string{id}, nil, &t)
	return t, err
}

func (c *Client) RestoreList(ctx context.Context, id string) (List, error) {
	var l List
	_, err := c.Do(ctx, "POST", "/api/v1/lists/{id}/restore", []string{id}, nil, &l)
	return l, err
}

func (c *Client) Task(ctx context.Context, id string) (Task, error) {
	var t Task
	_, err := c.Do(ctx, "GET", "/api/v1/tasks/{id}", []string{id}, nil, &t)
	return t, err
}

func (c *Client) Subtasks(ctx context.Context, id string) ([]Task, error) {
	var page struct {
		Tasks []Task `json:"tasks"`
	}
	_, err := c.Do(ctx, "GET", "/api/v1/tasks/{id}/subtasks", []string{id}, nil, &page)
	return page.Tasks, err
}

// AddTask adds a task to a list (or under a task with AddSubtask). idem makes a retry safe.
func (c *Client) AddTask(ctx context.Context, listID string, fields map[string]any, idem string) (Task, error) {
	var t Task
	_, err := c.Do(ctx, "POST", "/api/v1/lists/{id}/tasks", []string{listID}, fields, &t, idemHeader(idem)...)
	return t, err
}

func (c *Client) AddSubtask(ctx context.Context, taskID string, fields map[string]any, idem string) (Task, error) {
	var t Task
	_, err := c.Do(ctx, "POST", "/api/v1/tasks/{id}/subtasks", []string{taskID}, fields, &t, idemHeader(idem)...)
	return t, err
}

func idemHeader(k string) []string {
	if k == "" {
		return nil
	}
	return []string{"Idempotency-Key", k}
}

// Patch changes the fields given. ifMatch (an etag) makes the server refuse if the task changed since.
func (c *Client) Patch(ctx context.Context, id string, fields map[string]any, ifMatch string) (Task, error) {
	var t Task
	var hdr []string
	if ifMatch != "" {
		hdr = []string{"If-Match", ifMatch}
	}
	_, err := c.Do(ctx, "PATCH", "/api/v1/tasks/{id}", []string{id}, fields, &t, hdr...)
	return t, err
}

func (c *Client) Complete(ctx context.Context, id string) (Task, error) {
	var t Task
	_, err := c.Do(ctx, "POST", "/api/v1/tasks/{id}/complete", []string{id}, nil, &t)
	return t, err
}

func (c *Client) Reopen(ctx context.Context, id string) (Task, error) {
	var t Task
	_, err := c.Do(ctx, "POST", "/api/v1/tasks/{id}/reopen", []string{id}, nil, &t)
	return t, err
}

func (c *Client) DeleteTask(ctx context.Context, id string) error {
	_, err := c.Do(ctx, "DELETE", "/api/v1/tasks/{id}", []string{id}, nil, nil)
	return err
}

func (c *Client) Changes(ctx context.Context, cursor string) (Changes, error) {
	var ch Changes
	tmpl := "/api/v1/changes"
	if cursor != "" {
		tmpl += "?cursor=" + url.QueryEscape(cursor)
	}
	_, err := c.Do(ctx, "GET", tmpl, nil, nil, &ch)
	return ch, err
}

// FindList resolves what a person typed: a list's id, or its name (any case) when only one list has it.
func (c *Client) FindList(ctx context.Context, ref string) (List, error) {
	ls, err := c.Lists(ctx)
	if err != nil {
		return List{}, err
	}
	var byName []List
	for _, l := range ls {
		if l.ID == ref {
			return l, nil
		}
		if strings.EqualFold(l.Name, ref) {
			byName = append(byName, l)
		}
	}
	switch len(byName) {
	case 1:
		return byName[0], nil
	case 0:
		return List{}, fmt.Errorf("no list called %q (try: todone lists)", ref)
	}
	return List{}, fmt.Errorf("%d lists are called %q; use the id from: todone lists", len(byName), ref)
}

// Attachments lists the files on a task.
func (c *Client) Attachments(ctx context.Context, taskID string) ([]Attachment, error) {
	var out struct {
		Attachments []Attachment `json:"attachments"`
	}
	_, err := c.Do(ctx, "GET", "/api/v1/tasks/{id}/attachments", []string{taskID}, nil, &out)
	return out.Attachments, err
}

// Attach puts a file on a task.
func (c *Client) Attach(ctx context.Context, taskID, name, mime string, data []byte) (Attachment, error) {
	var a Attachment
	_, err := c.Do(ctx, "POST", "/api/v1/tasks/{id}/attachments?name="+url.QueryEscape(name), []string{taskID}, RawBody{data, mime}, &a)
	return a, err
}

// Detach removes a file from its task.
func (c *Client) Detach(ctx context.Context, id string) error {
	_, err := c.Do(ctx, "DELETE", "/api/v1/attachments/{id}", []string{id}, nil, nil)
	return err
}

// Download writes an attached file's bytes to w.
func (c *Client) Download(ctx context.Context, id string, w io.Writer) (http.Header, error) {
	c.Used["GET /api/v1/attachments/{id}"] = true
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, "GET", c.BaseURL+"/api/v1/attachments/"+url.PathEscape(id), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.Key)
		res, err := c.HTTP.Do(req)
		if err != nil {
			return nil, err
		}
		if res.StatusCode == http.StatusTooManyRequests && attempt < c.MaxRetries {
			wait, _ := strconv.Atoi(res.Header.Get("Retry-After"))
			res.Body.Close()
			c.Sleep(time.Duration(max(wait, 1)) * time.Second)
			continue
		}
		defer res.Body.Close()
		if res.StatusCode >= 400 {
			data, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
			return res.Header, apiError(res.StatusCode, data)
		}
		_, err = io.Copy(w, res.Body)
		return res.Header, err
	}
}
