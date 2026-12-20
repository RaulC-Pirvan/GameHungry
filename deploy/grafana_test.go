package deploy

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

const (
	datasourcesFile = "grafana/provisioning/datasources/datasources.yaml"
	dashboardsDir   = "grafana/dashboards"
)

// provisionedDatasources returns the uids in Grafana's datasource file, checking each entry.
func provisionedDatasources(t *testing.T) map[string]bool {
	t.Helper()
	data, err := os.ReadFile(datasourcesFile)
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Datasources []struct {
			Name, UID, Type, URL string
			Editable             bool
		} `yaml:"datasources"`
	}
	if err := yaml.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	uids := map[string]bool{}
	for _, d := range f.Datasources {
		switch {
		case d.UID == "":
			t.Errorf("datasource %q has no uid: Grafana would make up one and dashboards couldn't refer to it", d.Name)
		case uids[d.UID]:
			t.Errorf("datasource uid %q appears twice", d.UID)
		}
		if d.Editable {
			t.Errorf("datasource %q is editable: UI changes would drift from the file", d.Name)
		}
		uids[d.UID] = true
	}
	if len(uids) == 0 {
		t.Fatal("no datasources parsed")
	}
	return uids
}

// datasourceUIDs collects every datasource uid a dashboard refers to, at any depth.
func datasourceUIDs(v any, out *[]string) {
	switch x := v.(type) {
	case map[string]any:
		if ds, ok := x["datasource"].(map[string]any); ok {
			if uid, ok := ds["uid"].(string); ok {
				*out = append(*out, uid)
			}
		}
		for _, child := range x {
			datasourceUIDs(child, out)
		}
	case []any:
		for _, child := range x {
			datasourceUIDs(child, out)
		}
	}
}

// TestGrafanaDashboards: every dashboard file loads, has a stable unique uid and title, and
// only uses datasources that are provisioned, so a dashboard never breaks after a fresh start.
func TestGrafanaDashboards(t *testing.T) {
	known := provisionedDatasources(t)
	uids, titles := map[string]string{}, map[string]string{}
	n := 0
	err := filepath.WalkDir(dashboardsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if filepath.Ext(path) != ".json" {
			t.Errorf("%s: only .json dashboards belong in %s", path, dashboardsDir)
			return nil
		}
		n++
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var dash map[string]any
		if err := json.Unmarshal(data, &dash); err != nil {
			t.Errorf("%s: %v", path, err)
			return nil
		}
		uid, _ := dash["uid"].(string)
		title, _ := dash["title"].(string)
		// Grafana limits uids to 40 characters; without one it generates a new uid each start.
		if uid == "" || len(uid) > 40 {
			t.Errorf("%s: uid %q must be set and at most 40 characters", path, uid)
		}
		if other, ok := uids[uid]; ok {
			t.Errorf("%s: uid %q already used by %s", path, uid, other)
		}
		uids[uid] = path
		// Titles must be unique within a folder (the directory).
		key := filepath.Dir(path) + "/" + title
		if title == "" {
			t.Errorf("%s: no title", path)
		} else if other, ok := titles[key]; ok {
			t.Errorf("%s: title %q already used by %s", path, title, other)
		}
		titles[key] = path
		// A numeric id is the database row of the instance it was exported from.
		if id, ok := dash["id"]; ok && id != nil {
			t.Errorf("%s: remove \"id\" (%v), it belongs to the Grafana it was exported from", path, id)
		}
		var refs []string
		datasourceUIDs(dash, &refs)
		for _, ref := range refs {
			// "${...}"/"$var" are template variables, "-- Grafana --"/"grafana" the built-in source.
			if strings.HasPrefix(ref, "$") || ref == "-- Grafana --" || ref == "grafana" {
				continue
			}
			if !known[ref] {
				t.Errorf("%s: datasource uid %q is not in %s", path, ref, datasourcesFile)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("no dashboards found")
	}
}

// TestGrafanaAlerting: every alert rule has a unique uid, queries provisioned datasources,
// has a condition that names one of its queries, a severity and a summary; and the
// notification policy sends to a contact point that exists.
func TestGrafanaAlerting(t *testing.T) {
	known := provisionedDatasources(t)
	known["__expr__"] = true // Grafana's server-side expressions (threshold, math, reduce)

	data, err := os.ReadFile("grafana/provisioning/alerting/rules.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var rules struct {
		Groups []struct {
			Name, Folder string
			Rules        []struct {
				UID, Title, Condition string
				Data                  []struct {
					RefID         string `yaml:"refId"`
					DatasourceUID string `yaml:"datasourceUid"`
				}
				Labels      map[string]string
				Annotations map[string]string
			}
		}
	}
	if err := yaml.Unmarshal(data, &rules); err != nil {
		t.Fatal(err)
	}
	uids := map[string]bool{}
	n := 0
	for _, g := range rules.Groups {
		if g.Folder == "" {
			t.Errorf("group %q has no folder", g.Name)
		}
		for _, r := range g.Rules {
			n++
			if r.UID == "" || len(r.UID) > 40 || uids[r.UID] {
				t.Errorf("rule %q: uid %q must be set, unique and at most 40 characters", r.Title, r.UID)
			}
			uids[r.UID] = true
			refs := map[string]bool{}
			for _, d := range r.Data {
				refs[d.RefID] = true
				if !known[d.DatasourceUID] {
					t.Errorf("rule %q: datasource uid %q is not provisioned", r.Title, d.DatasourceUID)
				}
			}
			if !refs[r.Condition] {
				t.Errorf("rule %q: condition %q is none of its queries", r.Title, r.Condition)
			}
			if s := r.Labels["severity"]; s != "critical" && s != "warning" {
				t.Errorf("rule %q: severity %q, want critical or warning", r.Title, s)
			}
			if r.Annotations["summary"] == "" {
				t.Errorf("rule %q: no summary, the notification would say nothing", r.Title)
			}
		}
	}
	if n == 0 {
		t.Fatal("no alert rules parsed")
	}

	data, err = os.ReadFile("grafana/provisioning/alerting/contact-points.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var cp struct {
		ContactPoints []struct{ Name string } `yaml:"contactPoints"`
		Policies      []struct{ Receiver string }
	}
	if err := yaml.Unmarshal(data, &cp); err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, c := range cp.ContactPoints {
		names[c.Name] = true
	}
	if len(cp.Policies) == 0 {
		t.Fatal("no notification policy: alerts would go nowhere")
	}
	for _, p := range cp.Policies {
		if !names[p.Receiver] {
			t.Errorf("policy sends to %q, which is not a contact point", p.Receiver)
		}
	}
}
