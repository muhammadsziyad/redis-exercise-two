package exercisetwo

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newMockServer creates a test HTTP server that simulates the Redis Enterprise API
func newMockServer(t *testing.T) (*httptest.Server, *APIClient) {
	t.Helper()

	dbStore := map[int]Database{}
	userStore := []User{}
	nextDBUID := 1
	nextUserUID := 1

	mux := http.NewServeMux()

	// POST /v1/bdbs - Create database
	mux.HandleFunc("/v1/bdbs", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var config DatabaseConfig
			json.NewDecoder(r.Body).Decode(&config)
			db := Database{
				UID:        nextDBUID,
				Name:       config.Name,
				Type:       config.Type,
				Status:     "active",
				MemorySize: config.MemorySize,
			}
			dbStore[nextDBUID] = db
			nextDBUID++
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(db)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	// DELETE /v1/bdbs/{uid}
	mux.HandleFunc("/v1/bdbs/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		// Extract UID from path: "/v1/bdbs/7" → last segment → "7"
		parts := strings.Split(strings.TrimSuffix(r.URL.Path, "/"), "/")
		lastPart := parts[len(parts)-1]
		uid, err := strconv.Atoi(lastPart)
		if err != nil {
			http.Error(w, `{"error":"invalid uid"}`, http.StatusBadRequest)
			return
		}

		if _, ok := dbStore[uid]; !ok {
			http.Error(w, `{"error":"database not found"}`, http.StatusNotFound)
			return
		}
		delete(dbStore, uid)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"status": "deleted"})
	})

	// POST /v1/users - Create user; GET /v1/users - List users
	mux.HandleFunc("/v1/users", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost:
			var config UserConfig
			json.NewDecoder(r.Body).Decode(&config)
			user := User{
				UID:   nextUserUID,
				Name:  config.Name,
				Email: config.Email,
				Role:  config.Role,
			}
			userStore = append(userStore, user)
			nextUserUID++
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(user)

		case http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(userStore)

		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})

	ts := httptest.NewTLSServer(mux)
	client := NewAPIClient(ts.URL, "admin@test.com", "testpass")
	client.HTTPClient = ts.Client()

	t.Cleanup(ts.Close)
	return ts, client
}

// TestCreateDatabase verifies a database is created and returns a valid UID
func TestCreateDatabase(t *testing.T) {
	_, client := newMockServer(t)

	uid, err := client.CreateDatabase("test-db")
	require.NoError(t, err, "CreateDatabase should not error")
	assert.Greater(t, uid, 0, "returned UID should be a positive integer")
}

// TestCreateDatabaseMultiple verifies UIDs are unique across multiple databases
func TestCreateDatabaseMultiple(t *testing.T) {
	_, client := newMockServer(t)

	uid1, err := client.CreateDatabase("db-one")
	require.NoError(t, err)
	uid2, err := client.CreateDatabase("db-two")
	require.NoError(t, err)

	assert.NotEqual(t, uid1, uid2, "each database should have a unique UID")
}

// TestCreateUser verifies all three required users can be created
func TestCreateUser(t *testing.T) {
	_, client := newMockServer(t)

	users := UsersToCreate()
	require.Len(t, users, 3, "UsersToCreate should return exactly 3 users")

	for _, u := range users {
		err := client.CreateUser(u)
		assert.NoError(t, err, "CreateUser should not error for user: %s", u.Name)
	}
}

// TestCreateUserFields verifies the required user fields are populated correctly
func TestCreateUserFields(t *testing.T) {
	users := UsersToCreate()

	expected := []struct {
		name  string
		email string
		role  string
	}{
		{"John Doe", "john.doe@example.com", "db_viewer"},
		{"Mike Smith", "mike.smith@example.com", "db_member"},
		{"Cary Johnson", "cary.johnson@example.com", "admin"},
	}

	require.Len(t, users, len(expected))
	for i, u := range users {
		assert.Equal(t, expected[i].name, u.Name)
		assert.Equal(t, expected[i].email, u.Email)
		assert.Equal(t, expected[i].role, u.Role)
	}
}

// TestListUsers verifies that users are returned after creation
func TestListUsers(t *testing.T) {
	_, client := newMockServer(t)

	// Initially empty
	users, err := client.ListUsers()
	require.NoError(t, err)
	assert.Empty(t, users)

	// Create 3 users
	for _, u := range UsersToCreate() {
		require.NoError(t, client.CreateUser(u))
	}

	// List should return 3
	users, err = client.ListUsers()
	require.NoError(t, err)
	assert.Len(t, users, 3, "should list exactly 3 users after creation")

	// Verify names match
	names := make([]string, len(users))
	for i, u := range users {
		names[i] = u.Name
	}
	assert.Contains(t, names, "John Doe")
	assert.Contains(t, names, "Mike Smith")
	assert.Contains(t, names, "Cary Johnson")
}

// TestDeleteDatabase verifies that a database can be deleted
func TestDeleteDatabase(t *testing.T) {
	_, client := newMockServer(t)

	uid, err := client.CreateDatabase("to-delete")
	require.NoError(t, err)

	err = client.DeleteDatabase(uid)
	assert.NoError(t, err, "DeleteDatabase should not error for a valid UID")
}

// TestFullWorkflow tests the complete sequence: create DB → create users → list → delete
func TestFullWorkflow(t *testing.T) {
	_, client := newMockServer(t)

	// Create DB
	uid, err := client.CreateDatabase("workflow-db")
	require.NoError(t, err)
	assert.Greater(t, uid, 0)

	// Create users
	for _, u := range UsersToCreate() {
		require.NoError(t, client.CreateUser(u))
	}

	// List users
	users, err := client.ListUsers()
	require.NoError(t, err)
	assert.Len(t, users, 3)

	// Verify each user's role
	roleMap := map[string]string{}
	for _, u := range users {
		roleMap[u.Email] = u.Role
	}
	assert.Equal(t, "db_viewer", roleMap["john.doe@example.com"])
	assert.Equal(t, "db_member", roleMap["mike.smith@example.com"])
	assert.Equal(t, "admin", roleMap["cary.johnson@example.com"])

	// Delete DB
	err = client.DeleteDatabase(uid)
	assert.NoError(t, err)
}
