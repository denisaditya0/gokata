package main

import (
	"fmt"
	"os"

	"github.com/denisaditya0/gokata/dbx/response"
	"github.com/denisaditya0/gokata/validate"
	"github.com/onsi/gomega"
)

func main() {
	gomega.RegisterFailHandler(func(message string, _ ...int) {
		fmt.Println("check failed:", message)
		os.Exit(1)
	})

	// A database result row, with no JMESPath expression needed.
	rows := []map[string]any{
		{"id": int64(7), "user_name": "alice", "active": true},
	}
	resp := response.New([]string{"id", "user_name", "active"}, rows, 0, 0, 0)
	validate.Len(resp.Rows, 1)
	validate.Field(resp.Rows[0], "user_name", "alice")
	validate.FieldExists(resp.Rows[0], "active")
	validate.Matches(resp.Rows[0], map[string]any{"id": int64(7), "active": true})
	validate.GreaterThan(resp.Rows[0]["id"], 0)
	validate.JSONSchema(resp.Rows[0], map[string]any{
		"type":     "object",
		"required": []any{"id", "user_name"},
	})

	// The same assertions work for any user-registered kind that exposes a Go value.
	user := struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}{ID: 7, Name: "alice"}
	validate.Matches(user, map[string]any{"id": int64(7), "name": "alice"})
	validate.Equal(user.Name, "alice")
	fmt.Println("all generic checks passed")
}
