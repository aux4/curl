package main

import (
	"strings"
	"testing"
)

func TestFormInput(t *testing.T) {
	headers, body, e := readFormInput(strings.NewReader(`{"headers":{"Authorization":"Bearer test"},"form":{"text":"a&b +","empty":""}}`))
	if e != nil || len(headers) != 2 || headers[1] != "Authorization: Bearer test" || body != "empty=&text=a%26b+%2B" {
		t.Fatal("form encoding failed")
	}
	for _, input := range []string{"", `{}`, `{"form":{}} {}`, `{"form":{},"url":"https://elsewhere"}`, `{"form":{},"headers":{"a":"b\r\nc"}}`} {
		if _, _, err := readFormInput(strings.NewReader(input)); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
}
