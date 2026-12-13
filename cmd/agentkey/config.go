package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

func fallbackEnv(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func ask(r *bufio.Reader, prompt, def string) (string, error) {
	fmt.Printf("%s [%s] ", prompt, def)
	v, err := r.ReadString('\n')
	if err != nil && (err != io.EOF || len(v) == 0) {
		return "", err
	}
	v = strings.TrimSpace(v)
	if v == "" {
		v = def
	}
	return v, nil
}

func askAutostart(reader *bufio.Reader, defaultAnswer string) (bool, error) {
	for {
		answer, err := ask(reader, "Start agent-key when you sign in (y/n)?", defaultAnswer)
		if err != nil {
			return false, err
		}
		switch strings.ToLower(answer) {
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		}
		fmt.Println("Enter y or n.")
	}
}
