package main

import (
	"encoding/json"
	"fmt"
	"os"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "Usage: aux4-curl <command> [options]\n")
		fmt.Fprintf(os.Stderr, "Commands: request, form, stream\n")
		os.Exit(1)
	}

	command := os.Args[1]
	switch command {
	case "form":
		runForm(os.Args[2:])
	case "request":
		runRequest(os.Args[2:])
	case "stream":
		runStream(os.Args[2:])
	case "oauth-begin", "oauth-complete", "oauth-authorize-url", "oauth-exchange", "oauth-refresh", "oauth-session-park", "oauth-session-poll", "oauth-session-callback":
		result, err := webGrant(command, os.Args[2:])
		if err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			os.Exit(1)
		}
		enc := json.NewEncoder(os.Stdout)
		enc.SetEscapeHTML(false)
		enc.Encode(result)
	case "oauth-login":
		runOAuthLogin(os.Args[2:])
	case "oauth-token":
		runOAuthToken(os.Args[2:])
	case "oauth-status":
		runOAuthStatus(os.Args[2:])
	case "oauth-logout":
		runOAuthLogout(os.Args[2:])
	case "auth-add":
		runAuthAdd(os.Args[2:])
	case "oauth-set-token":
		runOAuthSetToken(os.Args[2:])
	case "auth-request":
		runAuthRequest(os.Args[2:])
	case "auth-stream":
		runAuthStream(os.Args[2:])
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n", command)
		fmt.Fprintf(os.Stderr, "Available commands: request, form, stream, oauth-login, oauth-token, oauth-status, oauth-logout, oauth-set-token, auth-add, auth-request, auth-stream\n")
		os.Exit(1)
	}
}
