package api

import (
	"encoding/json"
	"testing"

	"github.com/capikit/capibox/internal/domain"
)

// Files and commands say a project by its name: no two of a workspace share
// one, and "none", which says that something is in no project, names none.
func TestAProjectHasANameOfItsOwn(t *testing.T) {
	s := restServer(t)
	made := func(name string) (p domain.Project) {
		t.Helper()
		code, body := s.restDo(t, "POST", "/projects", s.editor, `{"name":"`+name+`"}`)
		restWant(t, code, body, 201, name)
		if err := json.Unmarshal([]byte(body), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	shop, blog := made("Shop"), made("Blog")
	for name, want := range map[string]string{
		"Shop": "has a project with this name", " shop ": "has a project with this name",
		"none": "choose another name", "None": "choose another name", "": "required",
	} {
		code, body := s.restDo(t, "POST", "/projects", s.editor, `{"name":"`+name+`"}`)
		restWant(t, code, body, 400, `"field":"name"`, want)
		code, body = s.restDo(t, "PATCH", "/projects/"+blog.ID, s.editor, `{"name":"`+name+`"}`)
		restWant(t, code, body, 400, `"field":"name"`, want)
	}
	// Its own name, written another way, is not another project's.
	code, body := s.restDo(t, "PATCH", "/projects/"+shop.ID, s.editor, `{"name":"SHOP"}`)
	restWant(t, code, body, 200, "SHOP")
}

// --project puts a thing in a project, and none takes it out, for the
// container, the job and the build as for the kinds kept in the general table.
func TestProjectNoneTakesItOut(t *testing.T) {
	cliInfraServer(t, false)
	cliOK(t, "workspace", "project", "create", "Shop")
	capiOK(t, "container", "create", "web", "--image", "example.com/web:1", "--stopped", "--project", "Shop")
	capiOK(t, "job", "create", "report", "--image", "example.com/web:1", "--project", "Shop")
	capiOK(t, "build", "create", "tool", "--dockerfile", "FROM example.com/web:1", "--project", "Shop")
	capiOK(t, "volume", "create", "files", "--project", "Shop")
	for kind, name := range map[string]string{"container": "web", "job": "report", "build": "tool", "volume": "files"} {
		cliHas(t, capiOK(t, kind, "show", name, "-o", "yaml"), "project: Shop")
		cliHas(t, capiOK(t, kind, "edit", name, "--project", "none"), kind+"/"+name+" updated", `project: "Shop" -> ""`)
		cliLacks(t, capiOK(t, kind, "show", name, "-o", "yaml"), "project")
		cliHas(t, capiOK(t, kind, "edit", name, "--project", "none"), "unchanged")
		cliLacks(t, capiOK(t, kind, "list", "--project", "Shop"), name)
	}
	// Empty, it can be deleted.
	cliOK(t, "workspace", "project", "delete", "Shop", "--yes")
}
