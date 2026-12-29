package desk

import "errors"

// ErrUnavailable means the server cannot run containers.
var ErrUnavailable = errors.New("this server cannot run containers now: its log and the Overview page say why")

// ReasonUnavailable is the reason in the status of a container that is off
// because of that, and not because somebody turned it off.
const ReasonUnavailable = "Unavailable"
