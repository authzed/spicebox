---
name: git
triggers:
  - git
description: Git version control CLI
---

## Prerequisites

Git reads repository configuration from `.git/config` in the repository root and global config from `~/.gitconfig` (or `$XDG_CONFIG_HOME/git/config`). SSH-based remotes require read access to `~/.ssh/` for keys and known_hosts.

## Operations

### Read-only operations
Commands: `git status`, `git log`, `git diff`, `git show`, `git branch`, `git tag`, `git remote`, `git stash list`, `git blame`, `git shortlog`, `git describe`, `git rev-parse`

Read access to the repository working directory.

### Staging and committing
Commands: `git add`, `git commit`, `git reset`, `git stash`, `git stash pop`

Write access to the repository working directory and `.git/` directory.

### Branch management
Commands: `git checkout`, `git switch`, `git branch -d`, `git merge`, `git rebase`, `git cherry-pick`

Write access to the repository working directory and `.git/` directory.

### Remote operations
Commands: `git fetch`, `git pull`, `git push`, `git clone`

Requires network access to the remote host (e.g., `github.com`, `gitlab.com`, or self-hosted). SSH remotes require read access to `~/.ssh/`. HTTPS remotes may read credentials from `~/.git-credentials` or a credential helper.

### Submodule operations
Commands: `git submodule init`, `git submodule update`, `git submodule sync`

Requires network access for fetching submodule repositories. Write access to the submodule directories.
