# Garmin Connect MCP Server

A Go application that interacts with the Garmin Connect personal API to fetch authentication tokens.

## Overview

This application provides a simple command-line interface for authenticating with Garmin Connect's personal API. It supports two authentication modes: direct API key access and OAuth2 flow. The tool automatically reads configuration from `.env` files when used with `just`.

## Features

- ✅ Fetches personal API tokens from Garmin Connect
- ✅ Reads API keys from environment variables or `.env` file
- ✅ Automatic `.env` loading via Just
- ✅ Simple, dependency-free implementation (Go standard library only)
- ✅ Formatted JSON output
- ✅ Error handling with descriptive messages

## Quick Start

### 1. Clone and Setup

```bash
git clone <repository-url> garmin-connect-mcp
cd garmin-connect-mcp
```

### 2. Configure Authentication

Create a `.env` file from the template:

```bash
cp .env.example .env
echo "GARMIN_API_KEY=your-api-key-here" >> .env
```

Or set directly in your environment:

```bash
export GARMIN_API_KEY="your-api-key-here"
```

### 3. Run

Using `just` (recommended - automatically loads `.env`):

```bash
just --list         # See available commands
just get-token     # Fetch a token
```

Or run directly:

```bash
go run garmin_token.go
```

## Project Structure

```
garmin-connect-mcp/
├── garmin_token.go      # Simple curl emulator for token fetching
├── main.go              # Entry point script (main application)
├── auth/
│   └── auth.go          # Authentication logic & .env parsing
├── cmd/garmin-connect-mcp/
│   └── main.go          # Compiled application entry
├── justfile             # Just recipes with automatic .env loading
├── .env.example         # Environment variable template
├── .env                 # Local config (gitignored)
├── README.md            # This file - user documentation
├── AGENT.md             # Developer/agent documentation
├── go.mod               # Go module definition
└── go.sum               # Dependency checksums
```

## Prerequisites

- **Go 1.21+** installed
- **Just land** (optional, recommended for easy commands)
- Garmin Connect API key from [connectapi.garmin.com](https://connectapi.garmin.com/)

## Usage with Just

The `justfile` automatically reads `.env`, so no manual environment setup is needed:

```bash
# See all available commands
just --list

# Fetch personal API token
just get-token

# With custom API key in environment variable
export GARMIN_API_KEY="your-api-key"
just get-token
```

## Direct Go Execution

Without Just, run directly from source:

```bash
go run garmin_token.go      # Simple curl emulator
go run ./cmd/garmin-connect-mcp/main.go  # Full application
```

To build first:

```bash
go build -o bin/garmin-connect-mcp ./cmd/garmin-connect-mcp
./bin/garmin-connect-mcp
```

## Authentication Methods

### Method 1: Direct API Key

For users with direct API key access:

```bash
echo "GARMIN_API_KEY=your-key" >> .env
just get-token
```

### Method 2: OAuth2 (Recommended)

For production use with proper authentication flow:

```bash
cat > .env << EOF
GARMIN_OAUTH_CLIENT_ID=your-client-id
GARMIN_OAUTH_CLIENT_SECRET=your-client-secret
GARMIN_OAUTH_REFRESH_TOKEN=your-refresh-token  # Optional
