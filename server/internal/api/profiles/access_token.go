package profiles

import (
	"configflow/internal/auth"
	"configflow/internal/httpx"
)

func (h *Handler) accessToken(c *httpx.Ctx) (*httpx.Response, error) {
	r, err := h.repository(c.Context())
	if err != nil {
		return nil, err
	}
	id := c.Param("profile_id")
	var token string
	switch c.Method() {
	case "POST":
		token, err = r.UpdateProfileAccessToken(c.Context(), id, auth.NewAccessToken)
	case "DELETE":
		_, err = r.UpdateProfileAccessToken(c.Context(), id, nil)
	default:
		settings, err := r.SystemConfig(c.Context())
		if err != nil {
			return nil, err
		}
		token, _ = settings.ProfileTokens.Get(id)
	}
	if err != nil {
		return nil, err
	}
	return httpx.JSON(map[string]string{"access_token": token}), nil
}
