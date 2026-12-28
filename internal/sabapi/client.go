package sabapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	defaultTimeout = 15 * time.Second
)

// Client wraps SABnzbd's HTTP API.
type Client struct {
	baseURL string
	apiKey  string
	http    *http.Client
}

const redactedAPIKeyValue = "***redacted***"

type apiKeyRedactedError struct {
	err    error
	apiKey string
}

func (e apiKeyRedactedError) Error() string {
	msg := e.err.Error()
	if e.apiKey == "" {
		return msg
	}
	msg = strings.ReplaceAll(msg, e.apiKey, redactedAPIKeyValue)
	if escaped := url.QueryEscape(e.apiKey); escaped != e.apiKey {
		msg = strings.ReplaceAll(msg, escaped, redactedAPIKeyValue)
	}
	return msg
}

func (e apiKeyRedactedError) Unwrap() error {
	return e.err
}

func redactAPIKeyError(err error, apiKey string) error {
	if err == nil || apiKey == "" {
		return err
	}
	return apiKeyRedactedError{err: err, apiKey: apiKey}
}

// withoutQuery removes the query from the URL in a request error. It holds the
// values that the user sent, for example a news server password.
func withoutQuery(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		urlErr.URL, _, _ = strings.Cut(urlErr.URL, "?")
	}
	return err
}

// Option configures the Client.
type Option func(*Client)

// WithHTTPClient overrides the default HTTP client.
func WithHTTPClient(httpClient *http.Client) Option {
	return func(c *Client) {
		c.http = httpClient
	}
}

// NewClient constructs an API client.
func NewClient(baseURL, apiKey string, opts ...Option) (*Client, error) {
	if baseURL == "" {
		return nil, errors.New("base URL required")
	}
	if apiKey == "" {
		return nil, errors.New("API key required")
	}

	cleaned := strings.TrimSuffix(baseURL, "/")
	client := &Client{
		baseURL: cleaned,
		apiKey:  apiKey,
		http: &http.Client{
			Timeout: defaultTimeout,
		},
	}
	for _, opt := range opts {
		opt(client)
	}
	return client, nil
}

// do performs a request and returns the raw HTTP response.
func (c *Client) do(ctx context.Context, mode string, params url.Values) (*http.Response, error) {
	if params == nil {
		params = url.Values{}
	}
	params.Set("mode", mode)
	params.Set("apikey", c.apiKey)

	endpoint := c.baseURL + "/api"
	reqURL := endpoint + "?" + params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, redactAPIKeyError(withoutQuery(err), c.apiKey)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, redactAPIKeyError(withoutQuery(err), c.apiKey)
	}

	if resp.StatusCode >= 400 {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("sabnzbd API error: %s", resp.Status)
	}

	return resp, nil
}

// call performs a request and decodes JSON into dest if provided.
func (c *Client) call(ctx context.Context, mode string, params url.Values, dest any) error {
	if params == nil {
		params = url.Values{}
	}
	params.Set("output", "json")

	resp, err := c.do(ctx, mode, params)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	return decodeReply(resp.Body, dest)
}

// RefusedError reports a call that SABnzbd rejected in an HTTP 200 reply.
type RefusedError struct {
	// Reason is the server message, empty when SABnzbd gave none.
	Reason string
}

func (e *RefusedError) Error() string {
	reason := e.Reason
	if reason == "" {
		reason = "no reason given, no item was changed"
	}
	return "sabnzbd rejected the request: " + reason
}

// decodeReply returns a RefusedError for a {"status":false} reply and decodes
// any other reply into dest if provided.
func decodeReply(body io.Reader, dest any) error {
	data, err := io.ReadAll(body)
	if err != nil {
		return err
	}
	// status is an object or a list in some successful replies.
	var reply struct {
		Status json.RawMessage `json:"status"`
		Error  string          `json:"error"`
	}
	if err := json.Unmarshal(data, &reply); err != nil {
		return fmt.Errorf("decode sabnzbd reply: %w", err)
	}
	if string(reply.Status) == "false" {
		return &RefusedError{Reason: reply.Error}
	}
	if dest == nil {
		return nil
	}
	return json.Unmarshal(data, dest)
}

// jobURL matches a URL up to the end of a job name.
var jobURL = regexp.MustCompile(`(?is)(https?://)(?:[^/?#]*@)?([^/?#]*).*`)

// redactJobURL keeps only the host of a URL in a job name. SABnzbd names a job
// after its URL while it fetches the NZB, and also when the fetch failed. The
// API key of the indexer can be in the query or in the path.
func redactJobURL(name string) string {
	return jobURL.ReplaceAllString(name, "${1}${2}/"+redactedAPIKeyValue)
}

var (
	// messageURL matches a URL inside a message.
	messageURL = regexp.MustCompile(`(?i)(https?://)(?:[^/?#\s]*@)?([^/?#\s\]]*)[/?#][^\s\]]*`)
	// messageKey matches a key in the last part of a URL, which SABnzbd uses as
	// the file name if the indexer sends none.
	messageKey = regexp.MustCompile(`(?i)([?&](?:api_?key|passkey|token|r)=)[^&\s\]]+`)
)

// redactMessageURLs hides the same secrets as redactJobURL in a warning or a
// failure message, and keeps the text around the URL.
func redactMessageURLs(text string) string {
	text = messageURL.ReplaceAllString(text, "${1}${2}/"+redactedAPIKeyValue)
	return messageKey.ReplaceAllString(text, "${1}"+redactedAPIKeyValue)
}

// Queue returns current queue state, with redactJobURL applied to the names.
func (c *Client) Queue(ctx context.Context, start, limit int, search string) (*QueueResponse, error) {
	params := url.Values{}
	if start > 0 {
		params.Set("start", fmt.Sprintf("%d", start))
	}
	if limit > 0 {
		params.Set("limit", fmt.Sprintf("%d", limit))
	}
	if search != "" {
		params.Set("search", search)
	}

	var resp QueueEnvelope
	if err := c.call(ctx, "queue", params, &resp); err != nil {
		return nil, err
	}
	for i := range resp.Queue.Slots {
		slot := &resp.Queue.Slots[i]
		slot.Filename = redactJobURL(slot.Filename)
	}
	return &resp.Queue, nil
}

// QueueResponse models the queue API payload.
type QueueResponse struct {
	StatusResponse
	Slots    []QueueSlot `json:"slots"`
	Status   string      `json:"status"`
	SizeMB   string      `json:"mb"`
	MBLeft   string      `json:"mbleft"`
	TimeLeft string      `json:"timeleft"`
}

// StatusResponse is the server state in a queue reply. mode=status has no
// speed and can make SABnzbd look up its public address.
type StatusResponse struct {
	Version       string `json:"version"`
	Paused        *bool  `json:"paused"`         // nil if the reply has no such field
	Speed         string `json:"kbpersec"`       // KB/s
	SpeedLimit    string `json:"speedlimit"`     // percentage of the maximum bandwidth
	SpeedLimitAbs string `json:"speedlimit_abs"` // bytes per second, 0 for no limit
}

// LimitKBps returns the speed limit in the unit of Speed, or "" for no limit.
func (s StatusResponse) LimitKBps() string {
	limit, err := strconv.ParseFloat(s.SpeedLimitAbs, 64)
	if err != nil || limit <= 0 {
		return ""
	}
	return fmt.Sprintf("%.2f", limit/1024)
}

// Summary renders the state on one line, with "-" for what the reply left out.
func (s StatusResponse) Summary() string {
	paused, speed, limit := "-", "-", "-"
	if s.Paused != nil {
		paused = strconv.FormatBool(*s.Paused)
	}
	if s.Speed != "" {
		speed = s.Speed + "KB/s"
	}
	if kbps := s.LimitKBps(); kbps != "" {
		limit = kbps + "KB/s"
	} else if s.SpeedLimitAbs != "" {
		limit = "none"
	}
	return fmt.Sprintf("paused=%s speed=%s limit=%s", paused, speed, limit)
}

// QueueEnvelope is used for decoding the JSON container.
type QueueEnvelope struct {
	Queue QueueResponse `json:"queue"`
}

// QueueSlot represents an item in the queue.
type QueueSlot struct {
	NZOID      string `json:"nzo_id"`
	Filename   string `json:"filename"`
	Status     string `json:"status"`
	MB         string `json:"mb"`
	MBLeft     string `json:"mbleft"`
	Percentage string `json:"percentage"`
	Priority   string `json:"priority"`
	Category   string `json:"cat"`
	Script     string `json:"script"`
	TimeLeft   string `json:"timeleft"`
}

// DoneAndLeft renders the downloaded and the remaining MB. MB is the total.
func (s QueueSlot) DoneAndLeft() string {
	total, err := strconv.ParseFloat(s.MB, 64)
	left, leftErr := strconv.ParseFloat(s.MBLeft, 64)
	if err != nil || leftErr != nil {
		return "-/" + s.MBLeft
	}
	return fmt.Sprintf("%.2f/%s", total-left, s.MBLeft)
}

// QueueAction executes queue-affecting commands.
func (c *Client) QueueAction(ctx context.Context, name string, extra url.Values) error {
	params := url.Values{}
	params.Set("name", name)
	for key, vals := range extra {
		for _, v := range vals {
			params.Add(key, v)
		}
	}
	return c.call(ctx, "queue", params, nil)
}

// AddURL adds an NZB by URL.
func (c *Client) AddURL(ctx context.Context, nzbURL string, opts AddOptions) (*AddResponse, error) {
	params := url.Values{}
	params.Set("name", nzbURL)
	if opts.Category != "" {
		params.Set("cat", opts.Category)
	}
	if opts.Priority != nil {
		params.Set("priority", fmt.Sprintf("%d", *opts.Priority))
	}
	if opts.Password != "" {
		params.Set("password", opts.Password)
	}
	if opts.Script != "" {
		params.Set("script", opts.Script)
	}
	if opts.Name != "" {
		params.Set("nzbname", opts.Name)
	}
	var resp AddResponse
	if err := c.call(ctx, "addurl", params, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// AddFile uploads an NZB file via multipart form upload.
func (c *Client) AddFile(ctx context.Context, path string, opts AddOptions) (*AddResponse, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)

	fields := map[string]string{
		"mode":   "addfile",
		"apikey": c.apiKey,
		"output": "json",
	}
	if opts.Category != "" {
		fields["cat"] = opts.Category
	}
	if opts.Password != "" {
		fields["password"] = opts.Password
	}
	if opts.Script != "" {
		fields["script"] = opts.Script
	}
	if opts.Priority != nil {
		fields["priority"] = fmt.Sprintf("%d", *opts.Priority)
	}
	if opts.Name != "" {
		fields["nzbname"] = opts.Name
	}

	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			return nil, err
		}
	}

	part, err := writer.CreateFormFile("nzbfile", filepath.Base(path))
	if err != nil {
		return nil, err
	}
	if _, err := io.Copy(part, file); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api", body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("sabnzbd API error: %s", resp.Status)
	}

	var addResp AddResponse
	if err := decodeReply(resp.Body, &addResp); err != nil {
		return nil, err
	}
	return &addResp, nil
}

// AddLocalFile instructs SABnzbd to enqueue an NZB located on the server filesystem.
func (c *Client) AddLocalFile(ctx context.Context, remotePath string, opts AddOptions) (*AddResponse, error) {
	if strings.TrimSpace(remotePath) == "" {
		return nil, errors.New("remote path required")
	}
	params := url.Values{}
	params.Set("name", remotePath)
	if opts.Category != "" {
		params.Set("cat", opts.Category)
	}
	if opts.Priority != nil {
		params.Set("priority", fmt.Sprintf("%d", *opts.Priority))
	}
	if opts.Password != "" {
		params.Set("password", opts.Password)
	}
	if opts.Script != "" {
		params.Set("script", opts.Script)
	}
	if opts.Name != "" {
		params.Set("nzbname", opts.Name)
	}

	var resp AddResponse
	if err := c.call(ctx, "addlocalfile", params, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// QueuePause pauses an item or the entire queue if id empty.
func (c *Client) QueuePause(ctx context.Context, id string) error {
	if id == "" {
		return c.call(ctx, "pause", nil, nil)
	}
	params := url.Values{}
	params.Set("value", id)
	return c.QueueAction(ctx, "pause", params)
}

// QueueResume resumes an item or the entire queue if id empty.
func (c *Client) QueueResume(ctx context.Context, id string) error {
	if id == "" {
		return c.call(ctx, "resume", nil, nil)
	}
	params := url.Values{}
	params.Set("value", id)
	return c.QueueAction(ctx, "resume", params)
}

// QueueDelete removes items and returns the IDs that SABnzbd removed.
func (c *Client) QueueDelete(ctx context.Context, ids []string, withData bool) ([]string, error) {
	params := url.Values{}
	params.Set("name", "delete")
	if len(ids) > 0 {
		params.Set("value", strings.Join(ids, ","))
	}
	if withData {
		params.Set("del_files", "1")
	}
	var resp struct {
		NZOIDs []string `json:"nzo_ids"`
	}
	err := c.call(ctx, "queue", params, &resp)
	return resp.NZOIDs, err
}

// QueueSetPriority sets item priority (-1 low,0 normal,1 high,2 force).
func (c *Client) QueueSetPriority(ctx context.Context, id string, priority int) error {
	params := url.Values{}
	params.Set("name", "priority")
	params.Set("value", id)
	params.Set("value2", fmt.Sprintf("%d", priority))

	var resp struct {
		Position int `json:"position"`
	}
	if err := c.call(ctx, "queue", params, &resp); err != nil {
		return err
	}
	if resp.Position < 0 {
		return fmt.Errorf("item %s not found", id)
	}
	return nil
}

// QueueSetCategory updates an item's category.
func (c *Client) QueueSetCategory(ctx context.Context, id, category string) error {
	params := url.Values{}
	params.Set("value", id)
	params.Set("value2", category)
	return c.call(ctx, "change_cat", params, nil)
}

// QueueSetScript sets the post-processing script for an item.
func (c *Client) QueueSetScript(ctx context.Context, id, script string) error {
	params := url.Values{}
	params.Set("value", id)
	params.Set("value2", script)
	return c.call(ctx, "change_script", params, nil)
}

// QueueRename changes the display name of a queue item.
func (c *Client) QueueRename(ctx context.Context, id, name, password string) error {
	params := url.Values{}
	params.Set("value", id)
	params.Set("value2", name)
	if password != "" {
		params.Set("value3", password)
	}
	return c.QueueAction(ctx, "rename", params)
}

// QueueSwitchPosition moves an item to an absolute position (0-based). It fails
// when the item is already there: SABnzbd gives the same reply for an unknown
// item, an index outside the queue, and an item that did not move.
func (c *Client) QueueSwitchPosition(ctx context.Context, id string, position int) error {
	params := url.Values{}
	params.Set("value", id)
	params.Set("value2", fmt.Sprintf("%d", position))

	var resp struct {
		Result struct {
			Position int `json:"position"`
		} `json:"result"`
	}
	if err := c.call(ctx, "switch", params, &resp); err != nil {
		return err
	}
	if resp.Result.Position < 0 {
		return fmt.Errorf("sabnzbd did not move item %s to position %d", id, position)
	}
	return nil
}

// QueueSort sorts the queue by supported criteria.
func (c *Client) QueueSort(ctx context.Context, sortCrit, direction string) error {
	params := url.Values{}
	params.Set("sort", sortCrit)
	if direction != "" {
		params.Set("dir", direction)
	}
	return c.QueueAction(ctx, "sort", params)
}

// HistoryFilter selects history entries. SABnzbd applies it before the limit.
type HistoryFilter struct {
	Failed    bool
	Completed bool // SABnzbd before 4.2 ignores this
	Archived  bool // the archive instead of the visible history
	IDs       []string
}

// History fetches SAB history, see HistoryFiltered.
func (c *Client) History(ctx context.Context, failed bool, limit int) (*HistoryResponse, error) {
	return c.HistoryFiltered(ctx, HistoryFilter{Failed: failed}, limit)
}

// HistoryFiltered fetches the history entries that match filter. It drops the "Source" stage: for a job added by
// URL that stage is the full URL, which usually holds the indexer's API key.
// The names get redactJobURL and the failure messages redactMessageURLs for the
// same reason.
func (c *Client) HistoryFiltered(ctx context.Context, filter HistoryFilter, limit int) (*HistoryResponse, error) {
	params := url.Values{}
	if filter.Failed {
		params.Set("failed_only", "1")
	}
	if filter.Completed {
		params.Set("status", "Completed")
	}
	if filter.Archived {
		params.Set("archive", "1")
	}
	if len(filter.IDs) > 0 {
		params.Set("nzo_ids", strings.Join(filter.IDs, ","))
	}
	if limit > 0 {
		params.Set("limit", fmt.Sprintf("%d", limit))
	}

	var resp HistoryEnvelope
	if err := c.call(ctx, "history", params, &resp); err != nil {
		return nil, err
	}
	for i := range resp.History.Slots {
		slot := &resp.History.Slots[i]
		slot.Name = redactJobURL(slot.Name)
		slot.FailMessage = redactMessageURLs(slot.FailMessage)
		slot.StageLog = slices.DeleteFunc(slot.StageLog, func(s HistoryStage) bool { return s.Name == "Source" })
	}
	return &resp.History, nil
}

// HistoryResponse wraps history items.
type HistoryResponse struct {
	Slots []HistorySlot `json:"slots"`
	// Total counts all matching entries. Without a limit SABnzbd sends only
	// history_limit of them, 10 by default.
	Total int `json:"noofslots"`
}

// HistoryEnvelope decodes the outer container.
type HistoryEnvelope struct {
	History HistoryResponse `json:"history"`
}

// HistoryStage describes one processing stage of a history entry.
type HistoryStage struct {
	Name    string   `json:"name"`
	Actions []string `json:"actions"`
}

// HistorySlot describes a history entry.
type HistorySlot struct {
	NZOID       string         `json:"nzo_id"`
	Name        string         `json:"name"`
	Status      string         `json:"status"`
	Category    string         `json:"category"`
	FailMessage string         `json:"fail_message"`
	StageLog    []HistoryStage `json:"stage_log"`
	Completed   Stringish      `json:"completed"`
	Bytes       Stringish      `json:"bytes"`
	Storage     string         `json:"storage"`
}

// HistoryKnownIDs returns the ids that have a history entry, in the visible
// history or, with archive, also in the archive. SABnzbd before 3.2.0 ignores
// the id filter and sends other entries; then the full history is searched.
func (c *Client) HistoryKnownIDs(ctx context.Context, ids []string, archive bool) ([]string, error) {
	known := []string{}
	for _, archived := range []bool{false, true} {
		if archived && !archive {
			break
		}
		history, err := c.HistoryFiltered(ctx, HistoryFilter{IDs: ids, Archived: archived}, len(ids))
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(history.Slots, func(s HistorySlot) bool { return !slices.Contains(ids, s.NZOID) }) {
			if history, err = c.HistoryFiltered(ctx, HistoryFilter{Archived: archived}, history.Total); err != nil {
				return nil, err
			}
		}
		for _, slot := range history.Slots {
			if slices.Contains(ids, slot.NZOID) && !slices.Contains(known, slot.NZOID) {
				known = append(known, slot.NZOID)
			}
		}
	}
	return known, nil
}

// DeleteHistory removes items from history. SABnzbd moves them to its archive
// unless permanent is set, and reports success also for an unknown id; check
// with HistoryKnownIDs.
func (c *Client) DeleteHistory(ctx context.Context, ids []string, failed, all, permanent bool) error {
	params := url.Values{}
	params.Set("name", "delete")
	if permanent {
		params.Set("archive", "0")
	}
	switch {
	case all:
		params.Set("value", "all")
	case failed:
		params.Set("value", "failed")
	default:
		if len(ids) == 0 {
			return errors.New("no history ids provided")
		}
		params.Set("value", strings.Join(ids, ","))
	}
	return c.call(ctx, "history", params, nil)
}

// HistoryRetry re-queues a previously downloaded item.
func (c *Client) HistoryRetry(ctx context.Context, id string) error {
	params := url.Values{}
	params.Set("value", id)
	return c.call(ctx, "retry", params, nil)
}

// HistoryRetryAll re-queues all failed downloads.
func (c *Client) HistoryRetryAll(ctx context.Context) error {
	return c.call(ctx, "retry_all", nil, nil)
}

// HistoryMarkCompleted marks history entries as completed and removes incomplete data.
// SABnzbd reports success also for an unknown id; check with HistoryKnownIDs.
func (c *Client) HistoryMarkCompleted(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return errors.New("at least one history id required")
	}
	params := url.Values{}
	params.Set("name", "mark_as_completed")
	params.Set("value", strings.Join(ids, ","))
	return c.call(ctx, "history", params, nil)
}

// StatusDeleteOrphan deletes the specified orphaned job directory.
func (c *Client) StatusDeleteOrphan(ctx context.Context, path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("orphan path required")
	}
	params := url.Values{}
	params.Set("name", "delete_orphan")
	params.Set("value", path)
	return c.call(ctx, "status", params, nil)
}

// StatusDeleteAllOrphans removes all orphaned job directories.
func (c *Client) StatusDeleteAllOrphans(ctx context.Context) error {
	params := url.Values{}
	params.Set("name", "delete_all_orphan")
	return c.call(ctx, "status", params, nil)
}

// StatusAddOrphan re-adds an orphaned job back into the queue.
func (c *Client) StatusAddOrphan(ctx context.Context, path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("orphan path required")
	}
	params := url.Values{}
	params.Set("name", "add_orphan")
	params.Set("value", path)
	return c.call(ctx, "status", params, nil)
}

// StatusAddAllOrphans re-adds all orphaned jobs back into the queue.
func (c *Client) StatusAddAllOrphans(ctx context.Context) error {
	params := url.Values{}
	params.Set("name", "add_all_orphan")
	return c.call(ctx, "status", params, nil)
}

// ConfigGet retrieves configuration for a given section (and optional key).
func (c *Client) ConfigGet(ctx context.Context, section, key string) (map[string]any, error) {
	params := url.Values{}
	params.Set("section", section)
	if key != "" {
		params.Set("keyword", key)
	}
	resp := map[string]any{}
	if err := c.call(ctx, "get_config", params, &resp); err != nil {
		return nil, err
	}
	return resp, nil
}

// ConfigMismatch names a key for which SABnzbd stored another value than sabx
// sent. Stored is set only for a number or a boolean: a string can be a secret.
type ConfigMismatch struct {
	Key    string `json:"key"`
	Stored any    `json:"stored,omitempty"`
}

func (m ConfigMismatch) String() string {
	switch stored := m.Stored.(type) {
	case float64:
		return fmt.Sprintf("SABnzbd stored %s for %s", strconv.FormatFloat(stored, 'f', -1, 64), m.Key)
	case bool:
		return fmt.Sprintf("SABnzbd stored %t for %s", stored, m.Key)
	default:
		return "SABnzbd stored another value for " + m.Key
	}
}

// storedAsSent reports whether SABnzbd accepted the sent value. SABnzbd changes
// the form of a string or a list (letter case, separators, slashes), so only
// letters and digits count there. A password comes back as asterisks.
func storedAsSent(sent string, stored any) bool {
	sent = strings.ToLower(strings.TrimSpace(sent))
	off := slices.Contains([]string{"", "0", "no", "off", "false"}, sent)
	switch stored := stored.(type) {
	case bool:
		return stored != off
	case float64:
		number, err := strconv.ParseFloat(sent, 64)
		return sent == "" || (err == nil && number == stored) || (off && stored == 0)
	default:
		text := ""
		if stored != nil {
			text = fmt.Sprint(stored)
		}
		if text != "" && strings.Trim(text, "*") == "" {
			return true
		}
		plain := func(s string) string {
			return strings.Map(func(r rune) rune {
				if unicode.IsLetter(r) || unicode.IsDigit(r) {
					return unicode.ToLower(r)
				}
				return -1
			}, s)
		}
		return plain(sent) == plain(text)
	}
}

// ConfigSet sets configuration values and returns the keys for which SABnzbd
// stored another value. In a named section SABnzbd creates the item if the name
// is unknown; use ConfigUpdate to change an existing item.
func (c *Client) ConfigSet(ctx context.Context, section, name string, values url.Values) ([]ConfigMismatch, error) {
	params := url.Values{}
	params.Set("section", section)
	if name != "" {
		params.Set("name", name)
	}
	for key, vals := range values {
		for _, v := range vals {
			params.Add(key, v)
		}
	}
	var resp struct {
		Config map[string]json.RawMessage `json:"config"`
	}
	if err := c.call(ctx, "set_config", params, &resp); err != nil {
		return nil, err
	}

	// The reply has the stored item: an object, or a list of one in a named section.
	var stored map[string]any
	var items []map[string]any
	if json.Unmarshal(resp.Config[section], &items) == nil && len(items) == 1 {
		stored = items[0]
	} else {
		_ = json.Unmarshal(resp.Config[section], &stored) // without it nothing is compared
	}
	sent := values
	if name == "" {
		sent = url.Values{values.Get("keyword"): {values.Get("value")}}
	}
	var mismatches []ConfigMismatch
	for _, key := range slices.Sorted(maps.Keys(sent)) {
		value, ok := stored[key]
		if !ok || storedAsSent(sent.Get(key), value) {
			continue
		}
		mismatch := ConfigMismatch{Key: key}
		switch value.(type) {
		case bool, float64:
			mismatch.Stored = value
		}
		mismatches = append(mismatches, mismatch)
	}
	return mismatches, nil
}

// ConfigDelete removes config entries by keyword (supports named sections).
func (c *Client) ConfigDelete(ctx context.Context, section, name string) error {
	params := url.Values{}
	params.Set("section", section)
	params.Set("keyword", name)
	return c.call(ctx, "del_config", params, nil)
}

// NamedSections are the config sections that hold a list of named items.
var NamedSections = []string{"servers", "rss", "categories", "sorters"}

// ConfigItems returns the items of a named section. SABnzbd nests them as
// {"config":{"<section>":[...]}}.
func (c *Client) ConfigItems(ctx context.Context, section string) ([]map[string]any, error) {
	if !slices.Contains(NamedSections, section) {
		return nil, fmt.Errorf("config section %q has no named items", section)
	}
	params := url.Values{}
	params.Set("section", section)
	var resp struct {
		Config map[string][]map[string]any `json:"config"`
	}
	if err := c.call(ctx, "get_config", params, &resp); err != nil {
		return nil, err
	}
	return resp.Config[section], nil
}

// configItem finds an item by its name, by the display name that a server also
// has, or by a category name in another letter case. Several matches are an
// error.
func (c *Client) configItem(ctx context.Context, section, name string) (map[string]any, error) {
	items, err := c.ConfigItems(ctx, section)
	if err != nil {
		return nil, err
	}
	var names, matches []string
	var match map[string]any
	for _, item := range items {
		if item["name"] == name {
			return item, nil
		}
		names = append(names, fmt.Sprint(item["name"]))
		sameCategory := section == "categories" && strings.EqualFold(fmt.Sprint(item["name"]), name)
		if item["displayname"] == name || sameCategory {
			match = item
			matches = append(matches, fmt.Sprint(item["name"]))
		}
	}
	if len(matches) == 1 {
		return match, nil
	}
	if len(matches) > 1 {
		return nil, fmt.Errorf("%q matches more than one item in %s; use the name: %s", name, section, strings.Join(matches, ", "))
	}
	return nil, fmt.Errorf("no item named %q in %s (items: %s)", name, section, strings.Join(names, ", "))
}

// ConfigUpdate changes keys of an existing item in a named section. SABnzbd
// itself creates an item for an unknown name and ignores an unknown key.
func (c *Client) ConfigUpdate(ctx context.Context, section, name string, props map[string]string) ([]ConfigMismatch, error) {
	item, err := c.configItem(ctx, section, name)
	if err != nil {
		return nil, err
	}
	itemName := fmt.Sprint(item["name"])
	// SABnzbd keeps the case of a category in a hand-edited sabnzbd.ini, but an
	// update looks for the name in lower case and creates it if it is unknown.
	if section == "categories" && itemName != strings.ToLower(itemName) {
		return nil, fmt.Errorf("SABnzbd cannot update category %q, because its name is not in lower case; delete it and add it again", itemName)
	}
	// An RSS filter action has parameters that are not feed keys.
	filterAction := section == "rss" && props["filter_action"] != ""
	// These select the item; SABnzbd would create one named by "keyword".
	reserved := []string{"section", "name", "keyword"}
	values := url.Values{}
	for key, val := range props {
		if _, ok := item[key]; slices.Contains(reserved, key) || (!ok && !filterAction) {
			return nil, fmt.Errorf("cannot set %q on %s item %q", key, section, name)
		}
		values.Set(key, val)
	}
	// SABnzbd resets the usage counter of a server if an update omits its quota.
	if quota, ok := item["quota"].(string); ok && !values.Has("quota") {
		values.Set("quota", quota)
	}
	return c.ConfigSet(ctx, section, itemName, values)
}

// ConfigDeleteItem deletes an item of a named section. SABnzbd itself reports
// success for an unknown name.
func (c *Client) ConfigDeleteItem(ctx context.Context, section, name string) error {
	item, err := c.configItem(ctx, section, name)
	if err != nil {
		return err
	}
	return c.ConfigDelete(ctx, section, fmt.Sprint(item["name"]))
}

// ConfigSetPause schedules SABnzbd to resume after the specified minutes.
func (c *Client) ConfigSetPause(ctx context.Context, minutes int) error {
	if minutes < 0 {
		return errors.New("minutes must be >= 0")
	}
	params := url.Values{}
	params.Set("name", "set_pause")
	params.Set("value", fmt.Sprintf("%d", minutes))
	return c.call(ctx, "config", params, nil)
}

type apiKeyEnvelope struct {
	APIKey string `json:"apikey"`
}

// ConfigRotateAPIKey regenerates the main API key.
func (c *Client) ConfigRotateAPIKey(ctx context.Context) (string, error) {
	params := url.Values{}
	params.Set("name", "set_apikey")

	var env apiKeyEnvelope
	if err := c.call(ctx, "config", params, &env); err != nil {
		return "", err
	}
	return env.APIKey, nil
}

type nzbKeyEnvelope struct {
	NZBKey string `json:"nzbkey"`
}

// ConfigRotateNZBKey regenerates the NZB key.
func (c *Client) ConfigRotateNZBKey(ctx context.Context) (string, error) {
	params := url.Values{}
	params.Set("name", "set_nzbkey")

	var env nzbKeyEnvelope
	if err := c.call(ctx, "config", params, &env); err != nil {
		return "", err
	}
	return env.NZBKey, nil
}

type boolEnvelope struct {
	Value Boolish `json:"value"`
}

// ConfigRegenerateCertificates recreates HTTPS certificates when using defaults.
func (c *Client) ConfigRegenerateCertificates(ctx context.Context) (bool, error) {
	params := url.Values{}
	params.Set("name", "regenerate_certs")

	var env boolEnvelope
	if err := c.call(ctx, "config", params, &env); err != nil {
		return false, err
	}
	return bool(env.Value), nil
}

type backupEnvelope struct {
	Value struct {
		Result  bool   `json:"result"`
		Message string `json:"message"`
	} `json:"value"`
}

// ConfigCreateBackup creates a configuration backup and returns its path.
func (c *Client) ConfigCreateBackup(ctx context.Context) (bool, string, error) {
	params := url.Values{}
	params.Set("name", "create_backup")

	var env backupEnvelope
	if err := c.call(ctx, "config", params, &env); err != nil {
		return false, "", err
	}
	return env.Value.Result, env.Value.Message, nil
}

// ConfigPurgeLogFiles deletes SABnzbd's historical log files.
func (c *Client) ConfigPurgeLogFiles(ctx context.Context) error {
	params := url.Values{}
	params.Set("name", "purge_log_files")
	return c.call(ctx, "config", params, nil)
}

// ConfigSetDefault resets misc configuration keys to defaults.
func (c *Client) ConfigSetDefault(ctx context.Context, keywords []string) error {
	if len(keywords) == 0 {
		return errors.New("provide at least one keyword")
	}
	params := url.Values{}
	for _, key := range keywords {
		params.Add("keyword", key)
	}
	return c.call(ctx, "set_config_default", params, nil)
}

// ServerControl triggers restart/shutdown.
func (c *Client) ServerControl(ctx context.Context, mode string) error {
	return c.call(ctx, mode, nil, nil)
}

// MaxBandwidth returns the configured maximum bandwidth, or "" for none.
func (c *Client) MaxBandwidth(ctx context.Context) (string, error) {
	params := url.Values{}
	params.Set("section", "misc")
	params.Set("keyword", "bandwidth_max")
	var resp struct {
		Config struct {
			Misc struct {
				BandwidthMax string `json:"bandwidth_max"`
			} `json:"misc"`
		} `json:"config"`
	}
	err := c.call(ctx, "get_config", params, &resp)
	return resp.Config.Misc.BandwidthMax, err
}

// SpeedLimit sets the global speed limit.
func (c *Client) SpeedLimit(ctx context.Context, normalizedValue *string) error {
	params := url.Values{}
	params.Set("name", "speedlimit")
	if normalizedValue != nil {
		params.Set("value", *normalizedValue)
	} else {
		params.Set("value", "0")
	}
	return c.call(ctx, "config", params, nil)
}

// Version returns SABnzbd version info.
func (c *Client) Version(ctx context.Context) (*VersionResponse, error) {
	var resp VersionResponse
	if err := c.call(ctx, "version", nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// VersionResponse wraps version details.
type VersionResponse struct {
	Version string `json:"version"`
}

type translateEnvelope struct {
	Value string `json:"value"`
}

// Translate resolves SABnzbd translation strings for the active locale.
func (c *Client) Translate(ctx context.Context, key string) (string, error) {
	params := url.Values{}
	params.Set("value", key)

	var env translateEnvelope
	if err := c.call(ctx, "translate", params, &env); err != nil {
		return "", err
	}
	return env.Value, nil
}

// BrowseOptions configures parameters for SABnzbd's filesystem browser.
type BrowseOptions struct {
	Compact           bool
	ShowFiles         bool
	ShowHiddenFolders bool
}

// BrowseEntry models an entry returned by the browse API.
type BrowseEntry struct {
	Name        string `json:"name,omitempty"`
	Path        string `json:"path,omitempty"`
	Dir         bool   `json:"dir,omitempty"`
	CurrentPath string `json:"current_path,omitempty"`
}

type browseEnvelope struct {
	Paths json.RawMessage `json:"paths"`
}

// FullStatusOptions configures the fullstatus API call.
type FullStatusOptions struct {
	CalculatePerformance bool
	SkipDashboard        bool
}

type fullStatusEnvelope struct {
	Status map[string]any `json:"status"`
}

// FullStatus returns the comprehensive SABnzbd status payload.
func (c *Client) FullStatus(ctx context.Context, opts FullStatusOptions) (map[string]any, error) {
	params := url.Values{}
	if opts.CalculatePerformance {
		params.Set("calculate_performance", "1")
	}
	if opts.SkipDashboard {
		params.Set("skip_dashboard", "1")
	}

	var env fullStatusEnvelope
	if err := c.call(ctx, "fullstatus", params, &env); err != nil {
		return nil, err
	}
	return env.Status, nil
}

// Browse enumerates directories/files on the SABnzbd host.
func (c *Client) Browse(ctx context.Context, path string, opts BrowseOptions) ([]BrowseEntry, error) {
	params := url.Values{}
	if path != "" {
		params.Set("name", path)
	}
	if opts.Compact {
		params.Set("compact", "1")
	}
	if opts.ShowFiles {
		params.Set("show_files", "1")
	}
	if opts.ShowHiddenFolders {
		params.Set("show_hidden_folders", "1")
	}

	var env browseEnvelope
	if err := c.call(ctx, "browse", params, &env); err != nil {
		return nil, err
	}

	entries := []BrowseEntry{}
	if len(env.Paths) == 0 {
		return entries, nil
	}

	trimmed := strings.TrimSpace(string(env.Paths))
	if trimmed == "" {
		return entries, nil
	}

	useStruct := false
	if strings.HasPrefix(trimmed, "[") {
		for i := 1; i < len(trimmed); i++ {
			ch := trimmed[i]
			if ch == '{' {
				useStruct = true
				break
			}
			if ch == '[' || ch == ' ' || ch == '\n' || ch == '\t' || ch == '\r' {
				continue
			}
			break
		}
	}

	if useStruct {
		if err := json.Unmarshal(env.Paths, &entries); err == nil {
			return entries, nil
		}
	}

	var compact []string
	if err := json.Unmarshal(env.Paths, &compact); err != nil {
		return nil, err
	}

	for _, p := range compact {
		entries = append(entries, BrowseEntry{
			Name: p,
			Path: p,
		})
	}
	return entries, nil
}

// ServerStatsResponse captures aggregate usage metrics.
type ServerStatsResponse struct {
	Total   float64                       `json:"total"`
	Month   float64                       `json:"month"`
	Week    float64                       `json:"week"`
	Day     float64                       `json:"day"`
	Servers map[string]ServerUsageMetrics `json:"servers"`
}

// ServerUsageMetrics represents per-server throughput statistics.
type ServerUsageMetrics struct {
	Total           float64            `json:"total"`
	Month           float64            `json:"month"`
	Week            float64            `json:"week"`
	Day             float64            `json:"day"`
	Daily           map[string]float64 `json:"daily"`
	ArticlesTried   float64            `json:"articles_tried"`
	ArticlesSuccess float64            `json:"articles_success"`
}

// ServerStats fetches bandwidth utilisation statistics.
func (c *Client) ServerStats(ctx context.Context) (*ServerStatsResponse, error) {
	var stats ServerStatsResponse
	if err := c.call(ctx, "server_stats", nil, &stats); err != nil {
		return nil, err
	}
	return &stats, nil
}

// RSSNow triggers RSS fetch.
func (c *Client) RSSNow(ctx context.Context, name string) error {
	params := url.Values{}
	if name != "" {
		params.Set("name", name)
	}
	return c.call(ctx, "rss_now", params, nil)
}

// AddOptions are common for queue operations.
type AddOptions struct {
	Category string
	Priority *int
	Password string
	Script   string
	Name     string
}

// AddResponse represents addurl/addfile response payloads from SABnzbd.
type AddResponse struct {
	Status  Boolish  `json:"status"`
	NZOIDs  []string `json:"nzo_ids"`
	Error   string   `json:"error"`
	Message string   `json:"msg"`
}

// Stringish holds a value SABnzbd sends as either a JSON string or a number
// (e.g. history "completed" is a Unix timestamp number in SABnzbd 4+).
type Stringish string

// UnmarshalJSON accepts a JSON string, number, or null.
func (s *Stringish) UnmarshalJSON(data []byte) error {
	dataStr := strings.TrimSpace(string(data))
	if dataStr == "null" {
		*s = ""
		return nil
	}
	if len(dataStr) > 0 && dataStr[0] == '"' {
		var v string
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*s = Stringish(v)
		return nil
	}
	var n json.Number
	if err := json.Unmarshal(data, &n); err != nil {
		return fmt.Errorf("stringish: %w", err)
	}
	*s = Stringish(n.String())
	return nil
}

// Boolish handles SABnzbd's inconsistent boolean encoding.
type Boolish bool

// UnmarshalJSON supports boolean or string values.
func (b *Boolish) UnmarshalJSON(data []byte) error {
	dataStr := strings.TrimSpace(string(data))
	switch dataStr {
	case "true", "True", "TRUE", "1":
		*b = Boolish(true)
		return nil
	case "false", "False", "FALSE", "0":
		*b = Boolish(false)
		return nil
	}
	if len(dataStr) >= 2 && dataStr[0] == '"' && dataStr[len(dataStr)-1] == '"' {
		val := strings.Trim(string(dataStr[1:len(dataStr)-1]), " ")
		switch strings.ToLower(val) {
		case "true", "yes", "ok", "1":
			*b = Boolish(true)
			return nil
		case "false", "no", "0":
			*b = Boolish(false)
			return nil
		}
	}
	parsed, err := strconv.ParseBool(strings.Trim(string(dataStr), "\""))
	if err != nil {
		return err
	}
	*b = Boolish(parsed)
	return nil
}

// Warning represents a SABnzbd warning entry.
type Warning struct {
	Type   string `json:"type"`
	Text   string `json:"text"`
	Time   int64  `json:"time"`
	Origin string `json:"origin"`
}

type warningsEnvelope struct {
	Warnings []Warning `json:"warnings"`
}

// Warnings retrieves current warnings, with redactMessageURLs applied to them.
func (c *Client) Warnings(ctx context.Context) ([]Warning, error) {
	var resp warningsEnvelope
	if err := c.call(ctx, "warnings", nil, &resp); err != nil {
		return nil, err
	}
	for i := range resp.Warnings {
		resp.Warnings[i].Text = redactMessageURLs(resp.Warnings[i].Text)
	}
	return resp.Warnings, nil
}

// WarningsClear clears stored warnings.
func (c *Client) WarningsClear(ctx context.Context) error {
	params := url.Values{}
	params.Set("name", "clear")

	return c.call(ctx, "warnings", params, nil)
}

// ShowLog returns the SABnzbd log, followed by a copy of sabnzbd.ini. SABnzbd
// redacts the bundle, but parts of API keys can remain in the copy.
func (c *Client) ShowLog(ctx context.Context) (string, error) {
	resp, err := c.do(ctx, "showlog", nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

type scriptsEnvelope struct {
	Scripts []string `json:"scripts"`
}

// GetScripts returns available post-processing scripts.
func (c *Client) GetScripts(ctx context.Context) ([]string, error) {
	var resp scriptsEnvelope
	if err := c.call(ctx, "get_scripts", nil, &resp); err != nil {
		return nil, err
	}
	return resp.Scripts, nil
}

// QueueFile models an individual NZF file for a queue item.
type QueueFile struct {
	Filename string `json:"filename"`
	MBLeft   string `json:"mbleft"`
	MB       string `json:"mb"`
	Bytes    string `json:"bytes"`
	Age      string `json:"age"`
	NZFID    string `json:"nzf_id"`
	Status   string `json:"status"`
	Set      string `json:"set,omitempty"`
}

type filesEnvelope struct {
	Files []QueueFile `json:"files"`
}

// GetFiles lists the files belonging to a queue item.
func (c *Client) GetFiles(ctx context.Context, nzoID string) ([]QueueFile, error) {
	if strings.TrimSpace(nzoID) == "" {
		return nil, errors.New("nzo id required")
	}
	params := url.Values{}
	params.Set("value", nzoID)

	var resp filesEnvelope
	if err := c.call(ctx, "get_files", params, &resp); err != nil {
		return nil, err
	}
	return resp.Files, nil
}

// QueueDeleteFile removes an NZF entry from a queue item.
func (c *Client) QueueDeleteFile(ctx context.Context, nzoID, nzfID string) error {
	if strings.TrimSpace(nzoID) == "" || strings.TrimSpace(nzfID) == "" {
		return errors.New("nzo id and nzf id required")
	}
	params := url.Values{}
	params.Set("value", nzoID)
	params.Set("value2", nzfID)
	return c.QueueAction(ctx, "delete_nzf", params)
}

// QueueMoveFiles reorders NZF files within a queue item.
func (c *Client) QueueMoveFiles(ctx context.Context, action, nzoID string, nzfIDs []string, size *int) error {
	if strings.TrimSpace(action) == "" {
		return errors.New("action required")
	}
	if strings.TrimSpace(nzoID) == "" {
		return errors.New("nzo id required")
	}
	if len(nzfIDs) == 0 {
		return errors.New("at least one nzf id required")
	}
	params := url.Values{}
	params.Set("name", action)
	params.Set("value", nzoID)
	params.Set("nzf_ids", strings.Join(nzfIDs, ","))
	if size != nil {
		if *size <= 0 {
			return errors.New("size must be positive")
		}
		params.Set("size", fmt.Sprintf("%d", *size))
	}

	return c.call(ctx, "move_nzf_bulk", params, nil)
}

// QueueSetCompleteAction configures the completion action executed when the queue empties.
func (c *Client) QueueSetCompleteAction(ctx context.Context, action string) error {
	params := url.Values{}
	if action != "" {
		params.Set("value", action)
	}
	return c.QueueAction(ctx, "change_complete_action", params)
}

// QueueChangeOptions updates the post-processing level for specific queue items.
func (c *Client) QueueChangeOptions(ctx context.Context, nzoIDs []string, ppLevel int) error {
	if len(nzoIDs) == 0 {
		return errors.New("at least one nzo id required")
	}
	if ppLevel < 0 {
		return errors.New("pp level must be non-negative")
	}
	params := url.Values{}
	params.Set("value", strings.Join(nzoIDs, ","))
	params.Set("value2", fmt.Sprintf("%d", ppLevel))

	return c.call(ctx, "change_opts", params, nil)
}

// ServerConfig describes a configured news server.
type ServerConfig struct {
	Name         string  `json:"name"`
	DisplayName  string  `json:"displayname"`
	Host         string  `json:"host"`
	Port         int     `json:"port"`
	Timeout      int     `json:"timeout"`
	Username     string  `json:"username"`
	Password     string  `json:"password"`
	Connections  int     `json:"connections"`
	SSL          Boolish `json:"ssl"`
	SSLVerify    int     `json:"ssl_verify"`
	SSLCiphers   string  `json:"ssl_ciphers"`
	Enable       Boolish `json:"enable"`
	Required     Boolish `json:"required"`
	Optional     Boolish `json:"optional"`
	Retention    int     `json:"retention"`
	ExpireDate   string  `json:"expire_date"`
	Quota        string  `json:"quota"`
	UsageAtStart float64 `json:"usage_at_start"`
	Priority     int     `json:"priority"`
	Notes        string  `json:"notes"`
}

type serverConfigsEnvelope struct {
	Config struct {
		Servers []ServerConfig `json:"servers"`
	} `json:"config"`
}

// ServerConfigs returns the configured news servers.
func (c *Client) ServerConfigs(ctx context.Context) ([]ServerConfig, error) {
	params := url.Values{}
	params.Set("section", "servers")

	var env serverConfigsEnvelope
	if err := c.call(ctx, "get_config", params, &env); err != nil {
		return nil, err
	}
	return env.Config.Servers, nil
}

// Disconnect forces a temporary disconnect from all servers.
func (c *Client) Disconnect(ctx context.Context) error {
	return c.call(ctx, "disconnect", nil, nil)
}

// UnblockServer clears a temporarily blocked server.
func (c *Client) UnblockServer(ctx context.Context, name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("server name required")
	}
	params := url.Values{}
	params.Set("name", "unblock_server")
	params.Set("value", name)
	return c.call(ctx, "status", params, nil)
}

// PausePostProcessing pauses post-processing globally.
func (c *Client) PausePostProcessing(ctx context.Context) error {
	return c.call(ctx, "pause_pp", nil, nil)
}

// ResumePostProcessing resumes post-processing globally.
func (c *Client) ResumePostProcessing(ctx context.Context) error {
	return c.call(ctx, "resume_pp", nil, nil)
}

// CancelPostProcessing cancels post-processing for the provided NZO IDs.
func (c *Client) CancelPostProcessing(ctx context.Context, nzoIDs []string) error {
	if len(nzoIDs) == 0 {
		return errors.New("at least one nzo id required")
	}
	params := url.Values{}
	params.Set("value", strings.Join(nzoIDs, ","))
	return c.call(ctx, "cancel_pp", params, nil)
}

// WatchedNow triggers an immediate watched-folder scan.
func (c *Client) WatchedNow(ctx context.Context) error {
	return c.call(ctx, "watched_now", nil, nil)
}

// ResetQuota clears SABnzbd's download quota tracking.
func (c *Client) ResetQuota(ctx context.Context) error {
	return c.call(ctx, "reset_quota", nil, nil)
}

type evalSortEnvelope struct {
	Result string `json:"result"`
}

// EvalSort evaluates a sorting expression for a sample job.
func (c *Client) EvalSort(ctx context.Context, expression string, opts EvalSortOptions) (string, error) {
	params := url.Values{}
	params.Set("sort_string", expression)
	if opts.JobName != "" {
		params.Set("job_name", opts.JobName)
	}
	if opts.MultipartLabel != "" {
		params.Set("multipart_label", opts.MultipartLabel)
	}

	var env evalSortEnvelope
	if err := c.call(ctx, "eval_sort", params, &env); err != nil {
		return "", err
	}
	return env.Result, nil
}

// EvalSortOptions customises eval_sort API parameters.
type EvalSortOptions struct {
	JobName        string
	MultipartLabel string
}

type gcStatsEnvelope struct {
	Value []string `json:"value"`
}

// GCStats returns SABnzbd's internal garbage-collector statistics.
func (c *Client) GCStats(ctx context.Context) ([]string, error) {
	var env gcStatsEnvelope
	if err := c.call(ctx, "gc_stats", nil, &env); err != nil {
		return nil, err
	}
	return env.Value, nil
}

// RestartRepair triggers queue repair and application restart.
func (c *Client) RestartRepair(ctx context.Context) error {
	return c.call(ctx, "restart_repair", nil, nil)
}

// TestNotificationResult captures the outcome of a notification test call.
type TestNotificationResult struct {
	Success bool
	Message string
}

// TestNotification triggers SABnzbd's built-in notification testers (email, pushover, etc.).
func (c *Client) TestNotification(ctx context.Context, mode string, params url.Values) (*TestNotificationResult, error) {
	if params == nil {
		params = url.Values{}
	}
	err := c.call(ctx, mode, params, nil)
	var refused *RefusedError
	if errors.As(err, &refused) {
		return &TestNotificationResult{Message: refused.Reason}, nil
	}
	if err != nil {
		return nil, err
	}
	return &TestNotificationResult{Success: true}, nil
}

// ServerTestParams configures a server connectivity test.
type ServerTestParams struct {
	Server      string
	Host        string
	Port        int
	Username    string
	Password    string
	Connections int
	Timeout     int
	SSL         bool
	SSLVerify   int
	SSLCiphers  string
}

// ServerTestResult captures the outcome of a server connectivity test.
type ServerTestResult struct {
	Result  bool   `json:"result"`
	Message string `json:"message"`
}

type serverTestEnvelope struct {
	Value ServerTestResult `json:"value"`
}

// TestServer performs SABnzbd's built-in server connectivity test.
func (c *Client) TestServer(ctx context.Context, params ServerTestParams) (*ServerTestResult, error) {
	if strings.TrimSpace(params.Server) == "" {
		return nil, errors.New("server identifier required")
	}

	req := url.Values{}
	req.Set("name", "test_server")
	req.Set("server", params.Server)
	req.Set("host", params.Host)
	if params.Port > 0 {
		req.Set("port", fmt.Sprintf("%d", params.Port))
	}
	req.Set("username", params.Username)
	req.Set("password", params.Password)
	if params.Connections > 0 {
		req.Set("connections", fmt.Sprintf("%d", params.Connections))
	}
	if params.Timeout > 0 {
		req.Set("timeout", fmt.Sprintf("%d", params.Timeout))
	}
	if params.SSL {
		req.Set("ssl", "1")
	} else {
		req.Set("ssl", "0")
	}
	if params.SSLVerify >= 0 {
		req.Set("ssl_verify", fmt.Sprintf("%d", params.SSLVerify))
	}
	if params.SSLCiphers != "" {
		req.Set("ssl_ciphers", params.SSLCiphers)
	}

	var env serverTestEnvelope
	if err := c.call(ctx, "config", req, &env); err != nil {
		return nil, err
	}
	return &env.Value, nil
}
