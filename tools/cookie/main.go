package main

import (
	"flag"
	"fmt"
	"time"

	"heliosian/internal/auth"
	"heliosian/internal/env"
	"heliosian/internal/logging"
)

func main() {
	email := flag.String("email", "", "session email address")
	flag.Parse()
	key := env.Required("SESSION_KEY")
	if *email == "" {
		logging.Fatal("--email is required")
	}
	fmt.Println(auth.Token([]byte(key), *email, time.Now()))
}
