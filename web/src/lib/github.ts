/** owner/name, the way a GitHub repository is written. */
export const GITHUB_REPO_RE = /^[A-Za-z0-9](?:[A-Za-z0-9-]{0,38})\/[A-Za-z0-9._-]{1,100}$/

/** A repository as owner/name, from what may be a URL. */
export function repoName(repo: string | undefined): string {
  return (repo ?? '').trim().replace(/^https:\/\/github\.com\//, '').replace(/\.git$/, '')
}
