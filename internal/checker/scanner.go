package checker

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"tg-digital-footprint/internal/models"
)

type targetSite struct {
	Name          string
	URLTemplate   string
	NotFoundHints []string
}

var defaultSites = []targetSite{
	{Name: "GitHub", URLTemplate: "https://github.com/%s", NotFoundHints: []string{"Not Found"}},
	{Name: "GitLab", URLTemplate: "https://gitlab.com/%s", NotFoundHints: []string{"The page could not be found", "Sign in"}},
	{Name: "Reddit", URLTemplate: "https://www.reddit.com/user/%s/", NotFoundHints: []string{"Sorry, nobody on Reddit goes by that name"}},
	{Name: "Habr", URLTemplate: "https://habr.com/ru/users/%s/", NotFoundHints: []string{"Страница не найдена"}},
	{Name: "Medium", URLTemplate: "https://medium.com/@%s", NotFoundHints: []string{"404", "Out of nothing, something."}},
	{Name: "Pinterest", URLTemplate: "https://www.pinterest.com/%s/", NotFoundHints: []string{"User not found"}},
	{Name: "Steam", URLTemplate: "https://steamcommunity.com/id/%s", NotFoundHints: []string{"The specified profile could not be found"}},
	{Name: "Codeforces", URLTemplate: "https://codeforces.com/profile/%s", NotFoundHints: []string{"handle: User with handle"}},
	{Name: "LeetCode", URLTemplate: "https://leetcode.com/u/%s/", NotFoundHints: []string{"Page Not Found"}},
	{Name: "Dev.to", URLTemplate: "https://dev.to/%s", NotFoundHints: []string{"This page does not exist"}},
}

type Scanner struct {
	client *http.Client
}

func NewScanner() *Scanner {
	return &Scanner{
		client: &http.Client{
			Timeout: 8 * time.Second,
		},
	}
}

func (s *Scanner) ScanUsername(ctx context.Context, rawUsername string) models.FootprintReport {
	username := strings.TrimPrefix(strings.TrimSpace(rawUsername), "@")
	report := models.FootprintReport{
		Username:    username,
		SiteResults: make([]models.SiteResult, len(defaultSites)),
	}

	var wg sync.WaitGroup

	// 1. Запрос публичного профиля через GitHub API
	wg.Add(1)
	go func() {
		defer wg.Done()
		report.GitHub = s.fetchGitHub(ctx, username)
	}()

	// 2. Параллельная проверка наличия аккаунта на площадках
	for i, site := range defaultSites {
		wg.Add(1)
		go func(idx int, target targetSite) {
			defer wg.Done()
			report.SiteResults[idx] = s.checkSingleSite(ctx, target, username)
		}(i, site)
	}

	wg.Wait()
	return report
}

func (s *Scanner) checkSingleSite(ctx context.Context, target targetSite, username string) models.SiteResult {
	profileURL := fmt.Sprintf(target.URLTemplate, username)
	res := models.SiteResult{
		Site: target.Name,
		URL:  profileURL,
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, profileURL, nil)
	if err != nil {
		res.ErrorText = err.Error()
		return res
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) OSINT-Portfolio-Scanner/1.0")

	resp, err := s.client.Do(req)
	if err != nil {
		res.ErrorText = "timeout/network"
		return res
	}
	defer resp.Body.Close()

	res.Status = resp.StatusCode
	if resp.StatusCode != http.StatusOK {
		return res
	}

	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
	if err != nil {
		return res
	}
	bodyLower := strings.ToLower(string(bodyBytes))

	for _, hint := range target.NotFoundHints {
		if strings.Contains(bodyLower, strings.ToLower(hint)) {
			return res
		}
	}

	res.Found = true
	return res
}

func (s *Scanner) fetchGitHub(ctx context.Context, username string) models.GitHubProfile {
	apiURL := fmt.Sprintf("https://api.github.com/users/%s", username)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return models.GitHubProfile{}
	}
	req.Header.Set("User-Agent", "OSINT-Portfolio-Scanner/1.0")
	req.Header.Set("Accept", "application/vnd.github+json")

	resp, err := s.client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			resp.Body.Close()
		}
		return models.GitHubProfile{}
	}
	defer resp.Body.Close()

	var raw struct {
		Login       string `json:"login"`
		Name        string `json:"name"`
		Bio         string `json:"bio"`
		Company     string `json:"company"`
		Location    string `json:"location"`
		Blog        string `json:"blog"`
		PublicRepos int    `json:"public_repos"`
		Followers   int    `json:"followers"`
		CreatedAt   string `json:"created_at"`
		HTMLURL     string `json:"html_url"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return models.GitHubProfile{}
	}

	return models.GitHubProfile{
		Found:       true,
		Login:       raw.Login,
		Name:        raw.Name,
		Bio:         raw.Bio,
		Company:     raw.Company,
		Location:    raw.Location,
		Blog:        raw.Blog,
		PublicRepos: raw.PublicRepos,
		Followers:   raw.Followers,
		CreatedAt:   raw.CreatedAt,
		HTMLURL:     raw.HTMLURL,
	}
}