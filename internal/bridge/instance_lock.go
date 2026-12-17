package bridge

import "errors"

var ErrInstanceAlreadyRunning = errors.New("another instance already owns the browser bridge")
