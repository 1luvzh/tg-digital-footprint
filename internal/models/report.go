package models

type SiteResult struct {
	Site      string
	URL       string
	Found     bool
	Status    int
	ErrorText string
}

type GitHubProfile struct {
	Found       bool
	Login       string
	Name        string
	Bio         string
	Company     string
	Location    string
	Blog        string
	PublicRepos int
	Followers   int
	CreatedAt   string
	HTMLURL     string
}

type FootprintReport struct {
	Username    string
	GitHub      GitHubProfile
	SiteResults []SiteResult
}