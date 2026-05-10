// Package exercise2 demonstrates interaction with the Redis Enterprise
// REST API to create a database, manage users, and delete the database.
package exercisetwo

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// Config reads connection configuration from environment variables.
// Set the required environment variables before running the program:
const (
	defaultBaseURL   = "https://localhost:9443"
	defaultAdminUser = ""
	defaultAdminPass = ""
)

// Config reads connection configuration from environment variables.
// Set the required environment variables before running the program:
//
//	export RE_BASE_URL="https://<cluster-host>:9443"
//	export RE_ADMIN_USER="admin@example.com"
//	export RE_ADMIN_PASS="your-password"
type Config struct {
	BaseURL   string
	AdminUser string
	AdminPass string
}

// LoadConfig reads configuration values from environment variables.
// If an environment variable is not set, a default value will be used.
// RE_ADMIN_PASS must be set — the program will terminate if it is empty.
func LoadConfig() (*Config, error) {
	cfg := &Config{
		BaseURL:   getEnv("RE_BASE_URL", defaultBaseURL),
		AdminUser: getEnv("RE_ADMIN_USER", defaultAdminUser),
		AdminPass: os.Getenv("RE_ADMIN_PASS"),
	}

	if cfg.AdminPass == "" {
		return nil, fmt.Errorf(
			"RE_ADMIN_PASS environment variable wajib di-set.\n" +
				"  Contoh: export RE_ADMIN_PASS=\"your-admin-password\"\n" +
				"  Jalankan ulang setelah env var di-set.",
		)
	}

	return cfg, nil
}

// getEnv reads an environment variable; if it does not exist, it returns the fallback value.
func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}

// httpClient is configured to skip TLS verification for self-signed cluster certs
var defaultHTTPClient = &http.Client{
	Timeout: 30 * time.Second,
	Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
	},
}

// APIClient wraps the Redis Enterprise REST API
type APIClient struct {
	BaseURL    string
	Username   string
	Password   string
	HTTPClient *http.Client
}

// NewAPIClient creates a new Redis Enterprise API client
func NewAPIClient(baseURL, username, password string) *APIClient {
	return &APIClient{
		BaseURL:    baseURL,
		Username:   username,
		Password:   password,
		HTTPClient: defaultHTTPClient,
	}
}

// DatabaseConfig represents the payload for creating a new database
type DatabaseConfig struct {
	Name        string `json:"name"`
	Type        string `json:"type"`
	MemorySize  int    `json:"memory_size"`
	Replication bool   `json:"replication"`
}

// Database represents a Redis Enterprise database object (partial)
type Database struct {
	UID        int    `json:"uid"`
	Name       string `json:"name"`
	Type       string `json:"type"`
	Status     string `json:"status"`
	MemorySize int    `json:"memory_size"`
}

// UserConfig represents the payload for creating a new user
type UserConfig struct {
	Name       string `json:"name"`
	Email      string `json:"email"`
	Role       string `json:"role"`
	Password   string `json:"password"`
	AuthMethod string `json:"auth_method"`
}

// User represents a Redis Enterprise user object (partial)
type User struct {
	UID   int    `json:"uid"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

// doRequest performs an HTTP request to the Redis Enterprise API
func (c *APIClient) doRequest(method, path string, payload interface{}) ([]byte, int, error) {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, 0, fmt.Errorf("marshal payload: %w", err)
		}
		body = bytes.NewBuffer(data)
	}

	req, err := http.NewRequest(method, c.BaseURL+path, body)
	if err != nil {
		return nil, 0, fmt.Errorf("create request: %w", err)
	}

	req.SetBasicAuth(c.Username, c.Password)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("execute request: %w", err)
	}
	defer resp.Body.Close()

	respData, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("read response: %w", err)
	}

	return respData, resp.StatusCode, nil
}

// CreateDatabase creates a new Redis database and returns its UID
func (c *APIClient) CreateDatabase(name string) (int, error) {
	config := DatabaseConfig{
		Name:        name,
		Type:        "redis",
		MemorySize:  104857600, // 100 MB
		Replication: false,
	}

	data, status, err := c.doRequest("POST", "/v1/bdbs", config)
	if err != nil {
		return 0, err
	}
	if status != 200 {
		return 0, fmt.Errorf("create database failed (HTTP %d): %s", status, string(data))
	}

	var db Database
	if err := json.Unmarshal(data, &db); err != nil {
		return 0, fmt.Errorf("parse create-database response: %w", err)
	}

	return db.UID, nil
}

// CreateUser adds a new user to the Redis Enterprise cluster
func (c *APIClient) CreateUser(user UserConfig) error {
	data, status, err := c.doRequest("POST", "/v1/users", user)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("create user '%s' failed (HTTP %d): %s", user.Name, status, string(data))
	}
	return nil
}

// ListUsers fetches all users from the Redis Enterprise cluster
func (c *APIClient) ListUsers() ([]User, error) {
	data, status, err := c.doRequest("GET", "/v1/users", nil)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("list users failed (HTTP %d): %s", status, string(data))
	}

	var users []User
	if err := json.Unmarshal(data, &users); err != nil {
		return nil, fmt.Errorf("parse users response: %w", err)
	}
	return users, nil
}

// DeleteDatabase removes a database by its UID
func (c *APIClient) DeleteDatabase(uid int) error {
	data, status, err := c.doRequest("DELETE", fmt.Sprintf("/v1/bdbs/%d", uid), nil)
	if err != nil {
		return err
	}
	if status != 200 {
		return fmt.Errorf("delete database (UID %d) failed (HTTP %d): %s", uid, status, string(data))
	}
	return nil
}

// PrintUsers displays users in a formatted table
func PrintUsers(users []User) {
	fmt.Printf("\n%-30s %-20s %-35s\n", "Name", "Role", "Email")
	fmt.Println(strings.Repeat("-", 85))
	for _, u := range users {
		fmt.Printf("%-30s %-20s %-35s\n", u.Name, u.Role, u.Email)
	}
	fmt.Println(strings.Repeat("-", 85))
}

// UsersToCreate returns the three users required by the challenge specification
func UsersToCreate() []UserConfig {
	return []UserConfig{
		{
			Name:       "John Doe",
			Email:      "john.doe@example.com",
			Role:       "db_viewer",
			Password:   "R3dis@Temp2024!",
			AuthMethod: "regular",
		},
		{
			Name:       "Mike Smith",
			Email:      "mike.smith@example.com",
			Role:       "db_member",
			Password:   "R3dis@Temp2024!",
			AuthMethod: "regular",
		},
		{
			Name:       "Cary Johnson",
			Email:      "cary.johnson@example.com",
			Role:       "admin",
			Password:   "R3dis@Temp2024!",
			AuthMethod: "regular",
		},
	}
}

// Run executes the full Exercise 2 workflow
func Run() {
	fmt.Println("================================================================")
	fmt.Println("  Exercise 2: Working with Redis Enterprise REST API")
	fmt.Println("================================================================")

	cfg, err := LoadConfig()
	if err != nil {
		fmt.Printf("[ERROR] Gagal membaca konfigurasi: %v\n", err)
		return
	}

	fmt.Printf("[CONFIG] Base URL  : %s\n", cfg.BaseURL)
	fmt.Printf("[CONFIG] Admin User: %s\n", cfg.AdminUser)
	fmt.Printf("[CONFIG] Admin Pass: %s\n", strings.Repeat("*", len(cfg.AdminPass)))

	client := NewAPIClient(cfg.BaseURL, cfg.AdminUser, cfg.AdminPass)

	// Step 1: Create a new database
	fmt.Println("\n[Step 1] Creating new database 'challenge-api-db'...")
	dbUID, err := client.CreateDatabase("challenge-api-db")
	if err != nil {
		fmt.Printf("[ERROR] %v\n", err)
		return
	}
	fmt.Printf("[OK] Database 'challenge-api-db' created with UID: %d\n", dbUID)

	// Allow time for database provisioning
	fmt.Println("       Waiting 5 seconds for database to provision...")
	time.Sleep(5 * time.Second)

	// Step 2: Create three users
	fmt.Println("\n[Step 2] Creating three users...")
	users := UsersToCreate()
	for _, u := range users {
		if err := client.CreateUser(u); err != nil {
			fmt.Printf("[WARN] %v\n", err)
			continue
		}
		fmt.Printf("[OK] Created user: %-25s | Role: %-12s | Email: %s\n",
			u.Name, u.Role, u.Email)
	}

	// Step 3: List and display all users
	fmt.Println("\n[Step 3] Fetching and displaying all users...")
	allUsers, err := client.ListUsers()
	if err != nil {
		fmt.Printf("[ERROR] %v\n", err)
		return
	}
	PrintUsers(allUsers)
	fmt.Printf("[OK] Total users in cluster: %d\n", len(allUsers))

	// Step 4: Delete the created database
	fmt.Printf("\n[Step 4] Deleting database (UID: %d)...\n", dbUID)
	if err := client.DeleteDatabase(dbUID); err != nil {
		fmt.Printf("[ERROR] %v\n", err)
		return
	}
	fmt.Printf("[OK] Database (UID: %d) deleted successfully\n", dbUID)

	fmt.Println("\n[DONE] Exercise 2 completed successfully!")
}
