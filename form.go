package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
)

// Read one form and its headers as a unit. Credentials stay off the command
// line. The destination and HTTP method always come from the command itself.
func readFormInput(src io.Reader) ([]string, string, error) {
	var input struct {
		Headers map[string]string `json:"headers"`
		Form    map[string]string `json:"form"`
	}
	d := json.NewDecoder(src)
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || input.Form == nil || d.Decode(new(any)) != io.EOF {
		return nil, "", errors.New("expected one JSON object with a form and optional headers on stdin")
	}
	headers := []string{"Content-Type: application/x-www-form-urlencoded; charset=utf-8"}
	for k, v := range input.Headers {
		if strings.ContainsAny(k, ": \t\r\n") || strings.ContainsAny(v, "\r\n") || strings.EqualFold(k, "Content-Type") {
			return nil, "", errors.New("invalid form header")
		}
		headers = append(headers, k+": "+v)
	}
	values := url.Values{}
	for k, v := range input.Form {
		values.Set(k, v)
	}
	return headers, values.Encode(), nil
}

// Reuse the request engine without serializing credentials into argv.
func runForm(args []string) {
	if len(args) != 2 || args[0] == "" {
		fmt.Fprintln(os.Stderr, "A form URL is required")
		os.Exit(1)
	}
	headers, body, err := readFormInput(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	raw, _ := json.Marshal(headers)
	runRequest([]string{"POST", args[0], string(raw), body, "false", "", "", "", "", "false", args[1], "", "true"})
}
