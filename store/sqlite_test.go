package store

import "testing"

func TestFSContract(t *testing.T) {
	runStoreContract(t, func(t *testing.T) Store {
		fs, err := NewFS(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		return fs
	})
}
