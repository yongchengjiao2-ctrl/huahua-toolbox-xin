//go:build !windows

package cutgw

import "net/url"

func a6Proxy() *url.URL { return nil }
