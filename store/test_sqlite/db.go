package test_sqlite

import (
	"fmt"

	"github.com/Zerout/logpasta/random"
	"github.com/Zerout/logpasta/store"
	"github.com/Zerout/logpasta/store/sqlite"
)

func New() store.Store {
	return sqlite.New(ephemeralDbURI())
}

func ephemeralDbURI() string {
	name := random.String(10)
	return fmt.Sprintf("file:%s?mode=memory&cache=shared", name)
}
