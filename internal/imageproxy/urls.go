package imageproxy

import (
	"fmt"
	"net/url"
	"path"
	"strings"
)

const Route = "/telegram/image"

type Config struct {
	endpoint string
	enabled  bool
}

func NewConfig(publicBaseURL, enabled string) (Config, error) {
	var config Config

	switch strings.ToLower(enabled) {
	case "1", "true":
		config.enabled = true
	case "", "0", "false":
	default:
		return Config{}, fmt.Errorf("PROXY_IMAGES must be 0, 1, false or true")
	}

	if publicBaseURL == "" {
		if config.enabled {
			return Config{}, fmt.Errorf("PUBLIC_BASE_URL is required when PROXY_IMAGES is enabled")
		}
		return config, nil
	}

	base, err := parsePublicBaseURL(publicBaseURL)
	if err != nil {
		return Config{}, err
	}
	config.endpoint = base.JoinPath(Route).String()
	return config, nil
}

func parsePublicBaseURL(raw string) (*url.URL, error) {
	base, err := url.Parse(raw)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") ||
		base.Hostname() == "" || base.User != nil || base.ForceQuery ||
		strings.ContainsAny(raw, "?#") {
		return nil, fmt.Errorf("PUBLIC_BASE_URL must be an absolute HTTP(S) URL without credentials, query or fragment")
	}

	return base, nil
}

// Available reports whether tgfeed can publish links to the image proxy.
func (c Config) Available() bool {
	return c.endpoint != ""
}

func (c Config) Endpoint(values []string) (string, error) {
	enabled := c.enabled
	if len(values) > 0 {
		if len(values) != 1 {
			return "", fmt.Errorf("proxy_images must be set at most once")
		}
		switch strings.ToLower(values[0]) {
		case "1", "true":
			enabled = true
		case "0", "false":
			enabled = false
		default:
			return "", fmt.Errorf("proxy_images must be 0, 1, false or true")
		}
	}

	if !enabled {
		return "", nil
	}
	if c.endpoint == "" {
		return "", fmt.Errorf("PUBLIC_BASE_URL must be configured to enable proxy_images")
	}
	return c.endpoint, nil
}

func Rewrite(endpoint, source string) string {
	if endpoint == "" {
		return source
	}
	if _, err := parseSource(source); err != nil {
		return source
	}
	return endpoint + "?" + url.Values{"url": {source}}.Encode()
}

func parseSource(raw string) (*url.URL, error) {
	if len(raw) > 4096 {
		return nil, fmt.Errorf("image URL is too long")
	}

	source, err := url.Parse(raw)
	if err != nil || !allowedSource(source) {
		return nil, fmt.Errorf("image URL must refer to a file on the Telegram CDN")
	}

	return source, nil
}

func allowedSource(source *url.URL) bool {
	host := strings.ToLower(source.Hostname())
	return source.Scheme == "https" && source.User == nil && source.Fragment == "" &&
		(strings.EqualFold(source.Host, host) || strings.EqualFold(source.Host, host+":443")) &&
		isTelegramCDN(host) &&
		strings.HasPrefix(source.Path, "/file/") && path.Clean(source.Path) == source.Path &&
		!strings.ContainsAny(source.Path, "\\%")
}

func isTelegramCDN(host string) bool {
	return host == "cdn-telegram.org" || strings.HasSuffix(host, ".cdn-telegram.org") ||
		host == "telesco.pe" || strings.HasSuffix(host, ".telesco.pe")
}
