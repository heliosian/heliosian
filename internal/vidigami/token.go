package vidigami

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"google.golang.org/api/googleapi"
	"google.golang.org/api/secretmanager/v1"
)

const defaultPath = "/graphql-red-live"

var (
	tokenForm = regexp.MustCompile(`^[\x21-\x7e]{20,}$`)
	pathForm  = regexp.MustCompile(`^/graphql-\w+-live$`)
)

// Token works like a password for the account: it has no exported field and prints as [hidden].
type Token struct{ value, path string }

func (Token) Format(f fmt.State, _ rune) { fmt.Fprint(f, "[hidden]") }

type sentToken struct {
	Token string `json:"token"`
	Path  string `json:"path,omitempty"`
}

func ParseToken(data []byte) (Token, error) {
	var sent sentToken
	if json.Unmarshal(data, &sent) != nil {
		return Token{}, errors.New(`a token is sent as {"token": "..."}`)
	}
	value := strings.TrimSpace(sent.Token)
	if !tokenForm.MatchString(value) {
		return Token{}, errors.New("that is no vidigami token")
	}
	if sent.Path != "" && !pathForm.MatchString(sent.Path) {
		return Token{}, errors.New("path is the one vidigami's website asks its api at, such as " + defaultPath)
	}
	return Token{value: value, path: sent.Path}, nil
}

type Secret struct {
	secrets  *secretmanager.ProjectsSecretsService
	versions *secretmanager.ProjectsSecretsVersionsService
}

const SecretName = "projects/heliosian/secrets/heliosian-vidigami-token"

func OpenSecret(ctx context.Context) (*Secret, error) {
	service, err := secretmanager.NewService(ctx)
	if err != nil {
		return nil, err
	}
	return &Secret{secrets: service.Projects.Secrets, versions: service.Projects.Secrets.Versions}, nil
}

func (s *Secret) load(ctx context.Context) (Token, error) {
	version, err := s.versions.Access(SecretName + "/versions/latest").Context(ctx).Do()
	if failed, ok := errors.AsType[*googleapi.Error](err); ok && failed.Code == http.StatusNotFound {
		return Token{}, errNoToken
	}
	if err != nil {
		return Token{}, fmt.Errorf("read the vidigami token: %w", err)
	}
	data, err := base64.StdEncoding.DecodeString(version.Payload.Data)
	if err != nil {
		return Token{}, errors.New("read the vidigami token: it is not base64")
	}
	return ParseToken(data)
}

func (c *Client) keep(ctx context.Context, token Token) error {
	c.keeping.Lock()
	defer c.keeping.Unlock()
	data, err := json.Marshal(sentToken{Token: token.value, Path: token.path})
	if err != nil {
		return err
	}
	added, err := c.secret.secrets.AddVersion(SecretName, &secretmanager.AddSecretVersionRequest{
		Payload: &secretmanager.SecretPayload{Data: base64.StdEncoding.EncodeToString(data)},
	}).Context(ctx).Do()
	if err != nil {
		return fmt.Errorf("save the vidigami token: %w", err)
	}
	c.hold(token)
	newest := versionNumber(added.Name)
	err = c.secret.versions.List(SecretName).Pages(ctx, func(page *secretmanager.ListSecretVersionsResponse) error {
		for _, v := range page.Versions {
			if v.State == "DESTROYED" || versionNumber(v.Name) >= newest {
				continue
			}
			if _, err := c.secret.versions.Destroy(v.Name, &secretmanager.DestroySecretVersionRequest{}).Context(ctx).Do(); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		slog.Error("destroy the older vidigami tokens", "error", err)
	}
	return nil
}

func versionNumber(name string) int {
	n, _ := strconv.Atoi(name[strings.LastIndex(name, "/")+1:])
	return n
}

const checkQuery = `query GetSpace($spaceId: ID!) {
  space(id: $spaceId) { id pagesConnection(first: 1) { totalCount } }
}`

func (c *Client) Receive(ctx context.Context, token Token) error {
	var data struct {
		Space struct {
			PagesConnection struct {
				TotalCount int `json:"totalCount"`
			} `json:"pagesConnection"`
		} `json:"space"`
	}
	if err := c.query(ctx, &c.asked, token, "GetSpace", checkQuery, map[string]any{"spaceId": c.school.SpaceID}, &data); err != nil {
		return err
	}
	if data.Space.PagesConnection.TotalCount == 0 {
		return ErrTokenRefused
	}
	return c.keep(ctx, token)
}

func (c *Client) reload(ctx context.Context) error {
	c.keeping.Lock()
	defer c.keeping.Unlock()
	token, err := c.secret.load(ctx)
	if err != nil {
		return err
	}
	c.hold(token)
	return nil
}

func (c *Client) hold(token Token) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.token = token
}
