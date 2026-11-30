package network

import (
	"errors"
	"fmt"
	"io/ioutil"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"strings"

	"github.com/burmilla/os/config"
	httpRetry "github.com/burmilla/os/config/cloudinit/pkg"
	"github.com/burmilla/os/pkg/log"

	composeConfig "github.com/burmilla/os/pkg/libcompose/config"
	yaml "github.com/cloudfoundry-incubator/candiedyaml"
)

var (
	ErrNoNetwork = errors.New("Networking not available to load resource")
	ErrNotFound  = errors.New("Failed to find resource")
)

func GetServices(urls []string) ([]string, error) {
	return getServices(urls, "services")
}

func GetConsoles(urls []string) ([]string, error) {
	return getServices(urls, "consoles")
}

func GetEngines(urls []string) ([]string, error) {
	return getServices(urls, "engines")
}

func getServices(urls []string, key string) ([]string, error) {
	result := []string{}

	for _, url := range urls {
		indexURL := fmt.Sprintf("%s/index.yml", url)
		content, err := LoadResource(indexURL, true)
		if err != nil {
			log.Errorf("Failed to load %s: %v", indexURL, err)
			continue
		}

		services := make(map[string][]string)
		err = yaml.Unmarshal(content, &services)
		if err != nil {
			log.Errorf("Failed to unmarshal %s: %v", indexURL, err)
			continue
		}

		if list, ok := services[key]; ok {
			result = append(result, list...)
		}
	}

	return result, nil
}

func SetProxyEnvironmentVariables() {
	cfg := config.LoadConfig()
	if cfg.Rancher.Network.HTTPProxy != "" {
		err := os.Setenv("HTTP_PROXY", cfg.Rancher.Network.HTTPProxy)
		if err != nil {
			log.Errorf("Unable to set HTTP_PROXY: %s", err)
		}
	}
	if cfg.Rancher.Network.HTTPSProxy != "" {
		err := os.Setenv("HTTPS_PROXY", cfg.Rancher.Network.HTTPSProxy)
		if err != nil {
			log.Errorf("Unable to set HTTPS_PROXY: %s", err)
		}
	}
	if cfg.Rancher.Network.NoProxy != "" {
		err := os.Setenv("NO_PROXY", cfg.Rancher.Network.NoProxy)
		if err != nil {
			log.Errorf("Unable to set NO_PROXY: %s", err)
		}
	}
	if cfg.Rancher.Network.HTTPProxy != "" {
		config.Set("rancher.environment.http_proxy", cfg.Rancher.Network.HTTPProxy)
		config.Set("rancher.environment.HTTP_PROXY", cfg.Rancher.Network.HTTPProxy)
	}
	if cfg.Rancher.Network.HTTPSProxy != "" {
		config.Set("rancher.environment.https_proxy", cfg.Rancher.Network.HTTPSProxy)
		config.Set("rancher.environment.HTTPS_PROXY", cfg.Rancher.Network.HTTPSProxy)
	}
	if cfg.Rancher.Network.NoProxy != "" {
		config.Set("rancher.environment.no_proxy", cfg.Rancher.Network.NoProxy)
		config.Set("rancher.environment.NO_PROXY", cfg.Rancher.Network.NoProxy)
	}
}

func LoadFromNetworkWithCache(location string) ([]byte, error) {
	bytes := cacheLookup(location)
	if bytes != nil {
		return bytes, nil
	}
	return LoadFromNetwork(location)
}

func LoadFromNetwork(location string) ([]byte, error) {
	return loadFromNetwork(location, nil)
}

// LoadFromNetworkFresh fetches location while bypassing CDN caches where
// possible. raw.githubusercontent.com caches files for 5 minutes and ignores
// query strings, so a freshly pushed file (e.g. releases.yml) is not visible
// right away. For such URLs the file is fetched through the GitHub contents
// API instead, falling back to the raw URL if that fails (e.g. rate limit).
func LoadFromNetworkFresh(location string) ([]byte, error) {
	if apiURL, ok := githubContentsURL(location); ok {
		header := http.Header{}
		header.Set("Accept", "application/vnd.github.raw")
		bytes, err := loadFromNetwork(apiURL, header)
		if err == nil {
			cacheAdd(location, bytes)
			return bytes, nil
		}
		log.Warnf("Failed to load %s via GitHub API, falling back to %s (may be up to 5 minutes old): %v", apiURL, location, err)
	}
	return LoadFromNetwork(location)
}

// githubContentsURL converts https://raw.githubusercontent.com/OWNER/REPO/REF/PATH
// to the equivalent GitHub contents API URL. REF must not contain slashes.
func githubContentsURL(location string) (string, bool) {
	u, err := neturl.Parse(location)
	if err != nil || u.Host != "raw.githubusercontent.com" {
		return "", false
	}
	parts := strings.SplitN(strings.TrimPrefix(u.Path, "/"), "/", 4)
	if len(parts) != 4 || parts[0] == "" || parts[1] == "" || parts[2] == "" || parts[3] == "" {
		return "", false
	}
	api := neturl.URL{
		Scheme:   "https",
		Host:     "api.github.com",
		Path:     fmt.Sprintf("/repos/%s/%s/contents/%s", parts[0], parts[1], parts[3]),
		RawQuery: neturl.Values{"ref": {parts[2]}}.Encode(),
	}
	return api.String(), true
}

func loadFromNetwork(location string, header http.Header) ([]byte, error) {
	var err error

	if err = AllDefaultGWOK(DefaultRoutesCheckTimeout); err != nil {
		return nil, err
	}
	SetProxyEnvironmentVariables()

	net.DefaultResolver.PreferGo = true
	cfg := config.LoadConfig()
	client := httpRetry.NewHTTPClientHeader(header)
	client.MaxRetries = cfg.Rancher.HTTPLoadRetries
	log.Debugf("start trying LoadFromNetwork(%s)", location)
	bytes, err := client.GetRetry(location)
	if err != nil {
		log.Errorf("failed to LoadFromNetwork: %v", err)
		return nil, err
	}
	log.Debugf("LoadFromNetwork(%s) returned", location)
	cacheAdd(location, bytes)

	return bytes, nil
}

func LoadResource(location string, network bool) ([]byte, error) {
	if strings.HasPrefix(location, "http:/") || strings.HasPrefix(location, "https:/") {
		if !network {
			return nil, ErrNoNetwork
		}
		return LoadFromNetworkWithCache(location)
	} else if strings.HasPrefix(location, "/") {
		return ioutil.ReadFile(location)
	}

	return nil, ErrNotFound
}

func serviceURL(url, name string) string {
	return fmt.Sprintf("%s/%s/%s.yml", url, name[0:1], name)
}

func LoadServiceResource(name string, useNetwork bool, cfg *config.CloudConfig) ([]byte, error) {
	bytes, err := LoadResource(name, useNetwork)
	if err == nil {
		log.Debugf("Loaded %s from %s", name, name)
		return bytes, nil
	}
	if err == ErrNoNetwork || !useNetwork {
		return nil, ErrNoNetwork
	}

	urls := cfg.Rancher.Repositories.ToArray()
	for _, url := range urls {
		serviceURL := serviceURL(url, name)
		bytes, err = LoadResource(serviceURL, useNetwork)
		if err == nil {
			log.Debugf("Loaded %s from %s", name, serviceURL)
			return bytes, nil
		}
	}

	return nil, err
}

func LoadMultiEngineResource(name string) ([]byte, error) {
	composeConfigs := map[string]composeConfig.ServiceConfigV1{}
	if _, err := os.Stat(config.MultiDockerConfFile); err == nil {
		multiEngineBytes, err := ioutil.ReadFile(config.MultiDockerConfFile)
		if err != nil {
			return nil, err
		}
		err = yaml.Unmarshal(multiEngineBytes, &composeConfigs)
		if err != nil {
			return nil, err
		}
	}

	if _, ok := composeConfigs[name]; !ok {
		return nil, errors.New("Failed to found " + name + " from " + config.MultiDockerConfFile + " will load from network")
	}

	foundServiceConfig := map[string]composeConfig.ServiceConfigV1{}
	foundServiceConfig[name] = composeConfigs[name]
	bytes, err := yaml.Marshal(foundServiceConfig)
	if err == nil {
		return bytes, err
	}

	return nil, err
}

func UpdateCaches(urls []string, key string) error {
	for _, url := range urls {
		indexURL := fmt.Sprintf("%s/index.yml", url)
		content, err := UpdateCache(indexURL)
		if err != nil {
			return err
		}

		services := make(map[string][]string)
		err = yaml.Unmarshal(content, &services)
		if err != nil {
			return err
		}

		list := services[key]
		for _, name := range list {
			serviceURL := serviceURL(url, name)
			// no need to handle error
			UpdateCache(serviceURL)
		}
	}
	return nil
}

func UpdateCache(location string) ([]byte, error) {
	// move cache file to temp directory
	// (a missing cache file is fine: there is just nothing to restore)
	tempFile, err := cacheMove(location)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}

	content, err := LoadResource(location, true)
	if err != nil {
		if tempFile == "" {
			return nil, err
		}
		// move back old cache file
		if err := cacheMoveBack(tempFile); err != nil {
			return nil, err
		}
		return cacheLookup(location), nil
	}
	// remove old cache file
	if tempFile != "" {
		if err := os.Remove(tempFile); err != nil {
			return nil, err
		}
	}

	return content, nil
}
