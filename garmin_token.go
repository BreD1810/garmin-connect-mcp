package main

import (
	"fmt"
	"io"
	"net/http"
	"os"
)

const tokenEndpoint = "https://personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token"

func main() {
	// Try to load .env file first
	apiKey := getApiKeyFromFile()

	// Fall back to environment variable if not found in file
	if apiKey == "" {
		apiKey = os.Getenv("GARMIN_API_KEY")
	}

	// Validate API key was found
	if apiKey == "" {
		fmt.Println("Error: GARMIN_API_KEY is not set")
		fmt.Println("  - Set the environment variable: export GARMIN_API_KEY=your_key_here")
		fmt.Println("  - Or create a .env file with: GARMIN_API_KEY=your_key_here")
		os.Exit(1)
	}

	fmt.Printf("Garmin Connect API Token Request\n")
	fmt.Printf("================================\n\n")
	fmt.Printf("Endpoint: %s\n", tokenEndpoint)
	fmt.Printf("Authorization Header: ApiKey %s...\n\n", apiKey[:8])

	// Make the request
	resp, err := makeRequest(apiKey)
	if err != nil {
		fmt.Printf("Error making request: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	fmt.Printf("\nResponse Status: %s\n", resp.Status)
	fmt.Printf("Response Body: %s\n", string(body))
}

// getApiKeyFromFile reads the API key from a .env file if it exists
func getApiKeyFromFile() string {
	f, err := os.Open(".env")
	if err != nil {
		return ""
	}
	defer f.Close()

	content, _ := io.ReadAll(f)
	for _, line := range splitLines(string(content)) {
		parts := splitLine(line)
		if len(parts) == 2 && parts[0] == "GARMIN_API_KEY" {
			return parts[1]
		}
	}
	return ""
}

func makeRequest(apiKey string) (*http.Response, error) {
	client := &http.Client{}

	req, err := http.NewRequest("POST", tokenEndpoint, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", fmt.Sprintf("ApiKey %s", apiKey))
	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}

	return resp, nil
}

// splitLines splits content into lines (handles different line endings)
func splitLines(s string) []string {
	lines := make([]string, 0)
	current := ""
	for _, c := range s {
		if c == '\n' {
			lines = append(lines, current)
			current = ""
		} else {
			current += string(c)
		}
	}
	if current != "" {
		lines = append(lines, current)
	}
	return lines
}

// splitLine splits a line by the first space to get key and value
func splitLine(line string) []string {
	parts := make([]string, 0, 2)
	current := ""
	for _, c := range line {
		if c == ' ' || c == '\t' {
			parts = append(parts, current)
			current = ""
		} else {
			current += string(c)
		}
	}
	if current != "" {
		parts = append(parts, current)
	}
	return parts
}
