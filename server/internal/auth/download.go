package auth

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"configflow/internal/convert"
	"configflow/internal/httpx"
	"configflow/internal/lifecycle"
	"configflow/internal/model"
	"configflow/internal/repo"
	"configflow/internal/store"
	"configflow/internal/weburl"
)

// DownloadKind declares which resource a configuration download delivers.
type DownloadKind int

// Download targets without an explicit profile policy require unrestricted access.
const (
	CombinedSubscriptions DownloadKind = iota
	ProfileConfiguration
	SubscriptionProvider
	AggregationProvider
)

// Download holds the authorized rendering inputs, all from one generation.
type Download struct {
	Config *model.Config
	Head   *store.Head
}

var errDownloadDenied = errors.New("download not authorized")

func denyDownload(c *httpx.Ctx, scoped bool) *httpx.Response {
	if scoped {
		c.ProfileID = "" // Do not expose profile existence in X-ConfigFlow-Profile.
	}
	return httpx.Message(401, false, invalidOrMissingMsg)
}

// RegisterDownload mounts a self-authenticating GET. Scoped credentials resolve
// only the ordinary generated configuration, with no extra resource roots.
func RegisterDownload(router *httpx.Router, path, endpoint string, r *repo.Repository, kind DownloadKind, render func(*httpx.Ctx, Download) (*httpx.Response, error)) {
	route := router.GET(path, endpoint, func(c *httpx.Ctx) (*httpx.Response, error) {
		if r == nil {
			return nil, errors.New("auth: download repository is nil")
		}
		var scopedToken string
		var otherTokens []string
		var profileURL bool
		cfg, head, err := r.ConfigAtWithRoots(lifecycle.Detach(c.Context()), c.ProfileID, func(settings *model.SystemConfig) (repo.ResourceRoots, error) {
			result, err := ValidateSystemTokenOrJWT(c, r, &model.System{SystemConfig: *settings})
			if err != nil {
				return nil, err
			}
			if result.Valid {
				// A login or internal call can open a shared URL and receive the
				// main-credential version. That response must not be cached at the shared URL.
				if candidate, ok := c.Arg("token"); ok && IsTokenWithinLength(candidate) {
					profileURL = matchedProfile(settings, candidate) != ""
				}
				switch kind {
				case CombinedSubscriptions:
					return repo.ResourceRoots{"subscriptions": nil}, nil
				case SubscriptionProvider:
					return repo.ResourceRoots{"subscriptions": {c.Param("sub_id")}}, nil
				case AggregationProvider:
					return repo.ResourceRoots{"subscription_aggregations": {c.Param("agg_id")}}, nil
				}
				return nil, nil
			}
			profileURL = result.profileID != ""
			if !profileURL || result.profileID != c.ProfileID {
				return nil, errDownloadDenied
			}
			switch kind {
			case ProfileConfiguration, SubscriptionProvider, AggregationProvider:
				scopedToken, _ = settings.ProfileTokens.Get(result.profileID)
				otherTokens = append(otherTokens, settings.ConfigToken)
				for id, token := range settings.ProfileTokens.All() {
					if id != result.profileID {
						otherTokens = append(otherTokens, token)
					}
				}
				return nil, nil
			}
			return nil, errDownloadDenied
		})
		if errors.Is(err, errDownloadDenied) {
			return denyDownload(c, profileURL), nil
		}
		if err != nil {
			return nil, err
		}
		if scopedToken != "" {
			if kind == SubscriptionProvider && !convert.ReferencesProvider(c.Context(), cfg, "subscription", c.Param("sub_id")) ||
				kind == AggregationProvider && !convert.ReferencesProvider(c.Context(), cfg, "aggregation", c.Param("agg_id")) {
				return denyDownload(c, true), nil
			}
			cfg.SystemConfig.ConfigToken = scopedToken
			c.SetContext(context.WithValue(c.Context(), profileDownloadKey{}, true))
		}
		response, err := render(c, Download{Config: cfg, Head: head})
		if err == nil && response != nil {
			if scopedToken != "" {
				replaceEmbeddedTokens(response, scopedToken, otherTokens)
			}
			if profileURL {
				response.NoStore()
			}
		}
		return response, err
	})
	route.OnProfileError = func(c *httpx.Ctx, cause error) (*httpx.Response, error) {
		token, _ := c.Arg("token")
		if token == "" || (!errors.Is(cause, repo.ErrNotFound) && !errors.Is(cause, repo.ErrValidation)) {
			return nil, cause
		}
		result, err := ValidateSystemTokenOrJWT(c, r, nil)
		if err == nil && result.profileID != "" {
			return denyDownload(c, true), nil
		}
		return nil, cause
	}
}

var queryTokenParam = regexp.MustCompile(`[?&]token=`)

// Custom templates and provider content can contain previously copied links.
func replaceEmbeddedTokens(response *httpx.Response, scoped string, others []string) {
	body := response.Body()
	params := queryTokenParam.FindAllIndex(body, -1)
	if len(params) == 0 {
		return
	}
	// Generated credentials share a length. Look up complete values without
	// trying every profile's token at each link.
	values := make(map[int]map[string]bool)
	for _, token := range others {
		if token == "" || token == scoped {
			continue
		}
		for _, form := range []string{token, url.QueryEscape(token), weburl.Quote(token)} {
			if values[len(form)] == nil {
				values[len(form)] = make(map[string]bool)
			}
			values[len(form)][form] = true
		}
	}
	var replaced bytes.Buffer
	last := 0
	for _, param := range params {
		if param[0] < last {
			continue // Part of a raw value already replaced.
		}
		start := param[1]
		if size := queryTokenSize(body[start:], values); size > 0 {
			replaced.Write(body[last:start])
			replaced.WriteString(scoped)
			last = start + size
		}
	}
	if last > 0 {
		replaced.Write(body[last:])
		response.SetBody(replaced.Bytes())
	}
}

// A raw credential may itself contain a delimiter. Prefer the longest
// complete match, leaving suffixes of longer, unrelated values intact.
func queryTokenSize(value []byte, forms map[int]map[string]bool) int {
	longest := 0
	for size, tokens := range forms {
		if size <= longest || size > len(value) || !tokens[string(value[:size])] {
			continue
		}
		next, _ := utf8.DecodeRune(value[size:])
		if size == len(value) || strings.ContainsRune(`&#"',]}<>`, next) || unicode.IsSpace(next) {
			longest = size
		}
	}
	return longest
}
