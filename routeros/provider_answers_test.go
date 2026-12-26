package routeros

import (
	"fmt"
	"strings"
	"testing"
)

// testAnswer puts what a router answered into the log of the job, also when the test passes:
// the summary of testenv has nothing else of such a test than its skipped subtests, each with
// its last line. The subtest that passes is for its count: a test with none counts as skipped.
func testAnswer(t *testing.T, format string, args ...any) {
	t.Helper()
	answer := strings.Join(strings.Fields(fmt.Sprintf(format, args...)), " ") // one line
	t.Run("asked", func(*testing.T) {})
	t.Run("answer", func(t *testing.T) { t.Skip("not skipped, this is the answer: " + answer) })
}
