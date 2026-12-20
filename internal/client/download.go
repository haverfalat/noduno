package client

import (
	"fmt"
	"io"
	"net/http"
)

func (c Client) Download(path string, dst io.Writer) error {
	base, err := c.baseURL()
	if err != nil {
		return err
	}
	req, err := http.NewRequest("GET", base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	// Installer compilation can take longer than a regular API request.
	dl := *httpClient
	dl.Timeout = 0
	res, err := dl.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("download failed: %s", res.Status)
	}
	_, err = io.Copy(dst, res.Body)
	return err
}
