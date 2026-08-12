package mobilepush

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const firebaseMessagingScope = "https://www.googleapis.com/auth/firebase.messaging"

type serviceAccount struct {
	ClientEmail string `json:"client_email"`
	PrivateKey string `json:"private_key"`
	TokenURI   string `json:"token_uri"`
}

type fcmClient struct {
	projectID string
	account   serviceAccount
	key       *rsa.PrivateKey
	http      *http.Client
	mu        sync.Mutex
	token     string
	expiresAt time.Time
}

func newFCMClient(projectID, credentialsFile string) (*fcmClient, error) {
	raw, err := os.ReadFile(credentialsFile)
	if err != nil {
		return nil, fmt.Errorf("read Firebase credentials: %w", err)
	}
	var account serviceAccount
	if err := json.Unmarshal(raw, &account); err != nil {
		return nil, fmt.Errorf("decode Firebase credentials: %w", err)
	}
	if strings.TrimSpace(account.ClientEmail) == "" || strings.TrimSpace(account.PrivateKey) == "" || strings.TrimSpace(account.TokenURI) == "" {
		return nil, fmt.Errorf("Firebase credentials are missing client_email, private_key, or token_uri")
	}
	block, _ := pem.Decode([]byte(account.PrivateKey))
	if block == nil {
		return nil, fmt.Errorf("decode Firebase private key PEM")
	}
	var key *rsa.PrivateKey
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err == nil {
		var ok bool
		key, ok = parsed.(*rsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("Firebase private key is not RSA")
		}
	} else {
		key, err = x509.ParsePKCS1PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse Firebase private key: %w", err)
		}
	}
	return &fcmClient{
		projectID: strings.TrimSpace(projectID), account: account, key: key,
		http: &http.Client{Timeout: 15 * time.Second},
	}, nil
}

func (c *fcmClient) SendSync(ctx context.Context, token string, userID int64) (bool, error) {
	accessToken, err := c.accessToken(ctx)
	if err != nil {
		return false, err
	}
	payload := map[string]any{"message": map[string]any{
		"token": token,
		"data": map[string]string{"tz_sync": "1", "user_id": strconv.FormatInt(userID, 10)},
		"android": map[string]any{"priority": "HIGH"},
	}}
	body, err := json.Marshal(payload)
	if err != nil {
		return false, fmt.Errorf("encode FCM message: %w", err)
	}
	endpoint := "https://fcm.googleapis.com/v1/projects/" + url.PathEscape(c.projectID) + "/messages:send"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(body)))
	if err != nil {
		return false, fmt.Errorf("create FCM request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return false, fmt.Errorf("send FCM request: %w", err)
	}
	defer resp.Body.Close()
	responseBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return false, nil
	}
	responseText := string(responseBody)
	invalid := strings.Contains(responseText, "UNREGISTERED") || strings.Contains(responseText, "registration-token-not-registered")
	return invalid, fmt.Errorf("FCM returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(responseText))
}

func (c *fcmClient) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Add(time.Minute).Before(c.expiresAt) {
		return c.token, nil
	}
	now := time.Now()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claimsJSON, err := json.Marshal(map[string]any{
		"iss": c.account.ClientEmail, "scope": firebaseMessagingScope,
		"aud": c.account.TokenURI, "iat": now.Unix(), "exp": now.Add(time.Hour).Unix(),
	})
	if err != nil {
		return "", fmt.Errorf("encode OAuth claims: %w", err)
	}
	unsigned := header + "." + base64.RawURLEncoding.EncodeToString(claimsJSON)
	digest := sha256.Sum256([]byte(unsigned))
	signature, err := rsa.SignPKCS1v15(rand.Reader, c.key, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("sign OAuth assertion: %w", err)
	}
	assertion := unsigned + "." + base64.RawURLEncoding.EncodeToString(signature)
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.account.TokenURI, strings.NewReader(form.Encode()))
	if err != nil {
		return "", fmt.Errorf("create OAuth token request: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("request OAuth token: %w", err)
	}
	defer resp.Body.Close()
	responseBody, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("OAuth token endpoint returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(responseBody)))
	}
	var tokenResponse struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(responseBody, &tokenResponse); err != nil || tokenResponse.AccessToken == "" {
		return "", fmt.Errorf("decode OAuth token response: %w", err)
	}
	if tokenResponse.ExpiresIn <= 0 {
		tokenResponse.ExpiresIn = 3600
	}
	c.token = tokenResponse.AccessToken
	c.expiresAt = now.Add(time.Duration(tokenResponse.ExpiresIn) * time.Second)
	return c.token, nil
}
