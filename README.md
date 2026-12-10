`tgfeed` converts Telegram channels into RSS or Atom feeds suitable for any RSS reader of your choice. It runs as an HTTP server that dynamically scrapes t.me channel pages and generates RSS or Atom feeds on demand.

## Usage

Running using Docker:

```shell
$ docker compose up -d
```

This will start the tgfeed server on port 8080 (can be changed via HTTP_SERVER_PORT environment variable).

## API Endpoints

### Get Channel Feed

```
GET /telegram/channel/{username}
```

Generates a feed for the specified Telegram channel.

#### Path Parameters

- `username` - Telegram channel username (required)

#### Query Parameters

- `format` - Feed format, either "rss" or "atom" (default: "rss")
- `exclude` - List of words to exclude posts containing them, separated by `|` (optional)
- `exclude_case_sensitive` - Whether to match excluded words case-sensitively, "1" or "true" for case-sensitive (default: false)
- `proxy_images` - Set to `1` or `true` to serve Telegram CDN images through tgfeed, or `0` or `false` to use direct URLs. Defaults to `PROXY_IMAGES` and requires `PUBLIC_BASE_URL` when enabled.
- `cache_ttl` - Cache TTL in minutes, 0 to disable caching (default: 60)

#### Example

```
# Get RSS feed for "durov" channel
http://localhost:8080/telegram/channel/durov

# Get Atom feed for "durov" channel with exclusions
http://localhost:8080/telegram/channel/durov?format=atom&exclude=crypto|bitcoin

# Get RSS feed with no caching
http://localhost:8080/telegram/channel/durov?cache_ttl=0

# Get RSS with proxied Telegram photos and avatars
http://localhost:8080/telegram/channel/durov?proxy_images=1
```

## Environment Variables

- `UNSUPPORTED_MESSAGE_HTML` - Custom HTML message for unsupported post content. Use `{postDeepLink}` and `{postURL}` as placeholders for post links.
- `IMAGE_POST_TITLE_TEXT` - Custom title for image-only posts (default: "[🖼️ Image]")
- `USER_AGENT` - Custom User-Agent header for requests to t.me
- `HTTPS_PROXY` - Outbound HTTP proxy for accessing t.me and downloading proxied Telegram CDN images
- `PUBLIC_BASE_URL` - Public HTTP(S) address of tgfeed as seen by the feed reader, e.g. `https://feeds.example.org`. Include any path prefix configured on the reverse proxy.
- `PROXY_IMAGES` - Set to `1` or `true` to enable Telegram CDN image proxying by default (default: false). A feed subscription can override it with `proxy_images`.
- `ALLOWED_IPS` - Comma-separated list of allowed IP addresses or CIDR ranges (e.g., "10.0.0.0/24,192.168.1.1"). If not set, all IPs are allowed.
- `REVERSE_PROXY` - Set to "true" or "1" to trust X-Real-IP and X-Forwarded-For headers for IP extraction. Only enable this if ALLOWED_IPS are configured and tgfeed is behind a reverse proxy. (default: false)

Proxied images use the same IP allowlist as feeds. Successful image responses can be cached by readers for one hour. External image previews keep their original URLs.

## Example RSS Reader Configuration

When adding a feed to your RSS reader, use the URL:

```
http://your-server:8080/telegram/channel/channelname
```

Replace `channelname` with the username of the Telegram channel you want to follow.

## Docker Compose

The service can be run using Docker Compose. Customize the configuration through environment variables in the `compose.yaml` file. You can uncomment some config values there if you want to keep cache in Redis. Otherwise it will be kept in RAM (by default).