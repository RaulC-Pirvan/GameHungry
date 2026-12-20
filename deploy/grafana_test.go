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
