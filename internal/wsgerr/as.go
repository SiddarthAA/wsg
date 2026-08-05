package wsgerr

import "errors"

// As is errors.As, re-exported so callers of this package don't need to import
// both it and errors just to inspect an exit code.
func As(err error, target any) bool { return errors.As(err, target) }
