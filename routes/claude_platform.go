package routes

import (
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
)

const claudePlatformAccountID = "configured:claude-platform-oauth"
const claudePlatformAccountName = "Claude Platform OAuth"

var (
	errPlatformAccessToken = errors.New("Claude Platform OAuth access token is unavailable")
	platformAccessToken    = regexp.MustCompile(`^[a-zA-Z0-9._~+/-]+=*$`)
)

func readPlatformAccessToken(path string) (string, error) {
	const maxTokenSize = 32 << 10
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxTokenSize {
		return "", errPlatformAccessToken
	}
	file, err := os.Open(path)
	if err != nil {
		return "", errPlatformAccessToken
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxTokenSize+1))
	token := strings.TrimSpace(string(data))
	if err != nil || len(data) > maxTokenSize || !platformAccessToken.MatchString(token) {
		return "", errPlatformAccessToken
	}
	return token, nil
}
