package server

import "testing"

// UseSealer makes open the sealer of the servers built until the test ends (see RegisterSealer).
func UseSealer(t *testing.T, open SealerFactory) {
	t.Helper()
	sealerMu.Lock()
	sealer = open
	sealerMu.Unlock()
	t.Cleanup(func() {
		sealerMu.Lock()
		sealer = nil
		sealerMu.Unlock()
	})
}
