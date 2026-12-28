package root

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/avivsinai/sabx/internal/cobraext"
	"github.com/avivsinai/sabx/internal/output"
	"github.com/avivsinai/sabx/internal/sabapi"
)

// newSABConfig serves the named config sections with the rules of SABnzbd's
// get_dconfig, handle_*_api and del_from_section: replies are nested under
// "config", booleans are 0 or 1, set_config takes "keyword" as the item name
// before "name", and it creates an item for an unknown name.
func newSABConfig(t *testing.T) (*httptest.Server, map[string][]map[string]any) {
	t.Helper()

	defaults := map[string]map[string]any{
		"servers":    {"displayname": "", "host": "", "port": 119, "ssl": 0, "enable": 1, "required": 0, "optional": 0, "quota": "", "usage_at_start": 0},
		"categories": {"dir": "", "script": "Default", "priority": -100},
		"rss":        {"uri": []string{}, "cat": "", "enable": 0, "priority": -100},
	}
	config := map[string][]map[string]any{
		"servers":    {{"name": "news.example", "displayname": "News", "host": "news.example", "port": 563, "ssl": 1, "enable": 1, "required": 0, "optional": 0, "quota": "10G", "usage_at_start": 7}},
		"categories": {{"name": "*", "dir": "", "script": "None", "priority": 0}, {"name": "tv", "dir": "tv", "script": "Default", "priority": -100}},
		"rss":        {{"name": "feed", "uri": []string{"https://feed.example"}, "cat": "", "enable": 1, "priority": -100}},
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		section := q.Get("section")
		items, known := config[section]
		reply := map[string]any{"config": map[string]any{}}

		switch q.Get("mode") {
		case "set_config":
			if !known {
				reply = map[string]any{"status": false, "error": "Config item does not exist"}
				break
			}
			name := q.Get("keyword")
			if name == "" {
				name = q.Get("name")
			}
			if section == "categories" {
				name = strings.ToLower(name)
			}
			i := slices.IndexFunc(items, func(item map[string]any) bool { return item["name"] == name })
			if i < 0 {
				item := maps.Clone(defaults[section])
				item["name"] = name
				items = append(items, item)
				i = len(items) - 1
			}
			if section == "servers" && q.Get("quota") != items[i]["quota"] {
				items[i]["usage_at_start"] = 0
			}
			for key := range defaults[section] {
				if !q.Has(key) {
					continue
				}
				items[i][key] = q.Get(key)
				if n, err := strconv.Atoi(q.Get(key)); err == nil {
					items[i][key] = n
				}
			}
			config[section] = items
		case "del_config":
			config[section] = slices.DeleteFunc(items, func(item map[string]any) bool { return item["name"] == q.Get("keyword") })
			reply = map[string]any{"status": true}
		case "config": // name=test_server
			reply = map[string]any{"value": map[string]any{"result": true, "message": "tested " + q.Get("server")}}
		default:
			if known {
				reply["config"] = map[string]any{section: items}
			}
		}
		_ = json.NewEncoder(w).Encode(reply)
	}))
	t.Cleanup(server.Close)
	return server, config
}

func TestNamedConfigCommands(t *testing.T) {
	tests := []struct {
		args    string
		wantOut string
		twin    bool // a second server has the display name News
		// iniCategory is a third category.
		iniCategory string
		section     string
		fields      []string
		want        string // the items of section after the command, with their fields
		wantErr     bool
	}{
		{args: "server list", wantOut: "News"},
		{args: "server test News", wantOut: "tested news.example"},
		{args: "server test News", twin: true, wantErr: true},
		{args: "server test twin.example", twin: true, wantOut: "tested twin.example"},
		{args: "categories list", wantOut: "tv"},
		{args: "schedule list", wantErr: true},

		{args: "config set servers --name news.example --set host=new.example", section: "servers", fields: []string{"host", "usage_at_start"}, want: "news.example[new.example 7]"},
		{args: "config set servers --name News --set host=new.example", section: "servers", fields: []string{"host"}, want: "news.example[new.example]"},
		{args: "config set servers --name typo --set host=new.example", section: "servers", want: "news.example[]", wantErr: true},
		{args: "config delete servers --name News", twin: true, section: "servers", want: "news.example[] twin.example[]", wantErr: true},
		{args: "config set servers --set host=new.example", section: "servers", want: "news.example[]", wantErr: true},

		{args: "categories add movies", section: "categories", want: "*[] tv[] movies[]"},
		{args: "categories set tv --set dir=", section: "categories", fields: []string{"dir"}, want: "*[] tv[]"},
		{args: "categories set typo --set dir=x", section: "categories", want: "*[] tv[]", wantErr: true},
		{args: "categories delete TV", section: "categories", want: "*[]"},
		// A name from a hand-edited sabnzbd.ini keeps its case.
		{args: "categories delete anime", iniCategory: "Anime", section: "categories", want: "*[] tv[]"},
		{args: "categories set anime --set dir=x", iniCategory: "Anime", section: "categories", want: "*[] tv[] Anime[]", wantErr: true},

		{args: "rss add new --url https://new.example", section: "rss", fields: []string{"enable"}, want: "feed[1] new[1]"},
		{args: "rss set feed --set enabled=0", section: "rss", fields: []string{"enable"}, want: "feed[1]", wantErr: true},
		{args: "rss set feed --set filter_action=add --set keyword=junk", section: "rss", want: "feed[]", wantErr: true},
		{args: "rss delete typo", section: "rss", want: "feed[]", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.args, func(t *testing.T) {
			server, config := newSABConfig(t)
			if tc.twin {
				config["servers"] = append(config["servers"], map[string]any{"name": "twin.example", "displayname": "News"})
			}
			if tc.iniCategory != "" {
				config["categories"] = append(config["categories"], map[string]any{"name": tc.iniCategory, "dir": ""})
			}
			client, err := sabapi.NewClient(server.URL, "apikey")
			if err != nil {
				t.Fatal(err)
			}

			var out bytes.Buffer
			cmd := &cobra.Command{Use: "sabx", SilenceUsage: true, SilenceErrors: true}
			cmd.AddCommand(configCmd(), serverCmd(), categoriesCmd(), rssCmd(), scheduleCmd())
			cmd.SetArgs(strings.Fields(tc.args))
			app := &cobraext.App{Client: client, Printer: &output.Printer{Out: &out, Err: io.Discard}}
			err = cmd.ExecuteContext(cobraext.WithApp(context.Background(), app))

			if (err != nil) != tc.wantErr {
				t.Errorf("error = %v, want error: %v (output %q)", err, tc.wantErr, out.String())
			}
			if !strings.Contains(out.String(), tc.wantOut) {
				t.Errorf("output = %q, want it to contain %q", out.String(), tc.wantOut)
			}
			var got []string
			for _, item := range config[tc.section] {
				values := []any{}
				for _, field := range tc.fields {
					values = append(values, item[field])
				}
				got = append(got, fmt.Sprint(item["name"], values))
			}
			if state := strings.Join(got, " "); state != tc.want {
				t.Errorf("%s = %s, want %s", tc.section, state, tc.want)
			}
		})
	}
}

func TestConfigSetReportsAValueThatSABnzbdDidNotStore(t *testing.T) {
	const updated = "Config updated\n"
	for _, tc := range []struct {
		set    string
		stored string // the reply of SABnzbd 5.1.3
		want   string
	}{
		{set: "queue_limit=abc", stored: `{"queue_limit":20}`, want: "SABnzbd stored 20 for queue_limit"},
		{set: "enable_unrar=yes", stored: `{"enable_unrar":false}`, want: "SABnzbd stored false for enable_unrar"},
		{set: "nzb_key=new-secret", stored: `{"nzb_key":"old-secret"}`, want: "another value for nzb_key"},
		// Accepted values that come back in another form.
		{set: "enable_unrar=1", stored: `{"enable_unrar":true}`, want: updated},
		{set: "cleanup_list=.nfo, SFV", stored: `{"cleanup_list":["nfo","sfv"]}`, want: updated},
		{set: "url_base=sab/", stored: `{"url_base":"/sab"}`, want: updated},
		{set: "email_pwd=new-secret", stored: `{"email_pwd":"**********"}`, want: updated},
		{set: "fixed_ports=1", stored: `{}`, want: updated}, // not public
	} {
		sab := func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"config":{"misc":`+tc.stored+`}}`)
		}
		out := runQueueCmd(t, sab, configCmd(), "set", "misc", "--set", tc.set)
		if !strings.Contains(out, tc.want) || (out == updated) != (tc.want == updated) || strings.Contains(out, "secret") {
			t.Errorf("--set %s printed %q, want %q and no secret", tc.set, out, tc.want)
		}
	}
}

func TestSetJSONHasNoValues(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := `{"config":{"misc":{}}}`
		if r.URL.Query().Get("section") == "rss" {
			reply = `{"config":{"rss":[{"name":"feed","uri":["https://indexer.example/rss?r=typed-secret"]}]}}`
		}
		_, _ = io.WriteString(w, reply)
	}))
	defer server.Close()
	client, err := sabapi.NewClient(server.URL, "apikey")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		cmd  *cobra.Command
		args []string
	}{
		{configCmd(), []string{"set", "misc", "--set", "email_pwd=typed-secret"}},
		{rssCmd(), []string{"set", "feed", "--set", "uri=https://indexer.example/rss?r=typed-secret"}},
	} {
		var out bytes.Buffer
		tc.cmd.SetArgs(tc.args)
		app := &cobraext.App{Client: client, Printer: &output.Printer{JSON: true, Out: &out, Err: io.Discard}}
		if err := tc.cmd.ExecuteContext(cobraext.WithApp(context.Background(), app)); err != nil {
			t.Fatal(err)
		}
		key, _, _ := strings.Cut(tc.args[3], "=")
		if got := out.String(); strings.Contains(got, "typed-secret") || !strings.Contains(got, `"`+key+`"`) {
			t.Errorf("%s set printed %s, want the key %s without its value", tc.cmd.Name(), got, key)
		}
	}
}
