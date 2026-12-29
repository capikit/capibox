package api

import (
	"fmt"
	"testing"

	"github.com/capikit/capibox/internal/domain"
	"github.com/capikit/capibox/internal/infra"
	"github.com/capikit/capibox/internal/infra/supply"
)

// What somebody asks of a container that cannot do it now is answered with
// what to do, over the API and by the command, and without the name of the
// kind of the error, which is the code.
func TestAMistakeIsToldInWords(t *testing.T) {
	f := cliInfraServer(t, false)
	s := &restSetup{fixture: f, admin: f.key(t, f.admin.ID, "admin")}
	capiOK(t, "container", "create", "shop", "--image", "example.com/shop:1", "--port", "80", "--detach")
	capiOK(t, "container", "create", "off", "--image", "example.com/shop:1", "--port", "80", "--stopped")

	for _, c := range []struct{ path, body, want string }{
		{"/infra/container/shop/actions/request", `{}`, `"message":"container \"shop\" is still starting: try again in a moment"`},
		{"/infra/service/shop/actions/request", `{}`, `"message":"container \"shop\" is still starting: try again in a moment"`},
		{"/infra/container/off/actions/request", `{}`, `"message":"container \"off\" is turned off: start it first"`},
		{"/infra/container/off/actions/stop", `{}`, `"message":"container \"off\" is already turned off"`},
	} {
		code, body := s.restDo(t, "POST", c.path, s.admin, c.body)
		restWant(t, code, body, 409, `"code":"conflict"`, c.want)
	}
	capiFails(t, `container "shop" is still starting`, "container", "request", "shop")

	// Of several things applied together, the message is the one's own too.
	err := &infra.ResourceError{Resource: "container/web", Err: fmt.Errorf("%w: it is busy", domain.ErrConflict)}
	if got := inWords(err); got != "container/web: it is busy" {
		t.Errorf("one of several: %q", got)
	}
	if got := inWords(supply.ErrVolumeFileTooLarge); got != supply.ErrVolumeFileTooLarge.Error() {
		t.Errorf("without a kind: %q", got)
	}
}
