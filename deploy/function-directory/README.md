# Function directory for OpenMediaPlatform

*[Deutsch](README.de.md)*

A list of media functions by independent authors that run as container nodes in
[OpenMediaPlatform](https://github.com/infantilo/open-media-platform) (OMP). It is a plain Git repository: one JSON file per function, a free
check on every pull request, and a static page as the result. There is no server, no account and no fee. The images stay with their authors.

## What "listed" means

- The entry is formally valid: the format is right, the image exists under the stated digest, licence fields are filled in, and versions
  published earlier have not been changed.
- It does **not** mean that anyone reviewed the code, tested the function, checked it for malware or recommends it. Everybody decides
  that for their own installation. Licence statements are the authors' own; `confirmedByAuthor: false` means that somebody else entered them.
- The digest guarantees that exactly the listed image runs. It says nothing about whether that image is good.

## For administrators

In OMP: **Administration › Function directory › Add address …** and enter the address of the published `index.json`, for example
`https://<owner>.github.io/<repository>/index.json`. Then search, look at the details and import. Before each import OMP shows what the function
may do (for example read and write all media flows, or use the host network) and does nothing without your confirmation.

- **No internet at the site:** on a machine with internet and Podman run `omp-directory pack -o <folder> .`, carry the folder over and set
  `OMP_FUNCTION_DIRECTORIES=<folder>` on the orchestrator. The images are included and are checked against the digest.
- **Your own directory** (company, private): copy this repository, or serve the output of `omp-directory build` from any web server. OMP can use several
  directories at once. OMP cannot log in to a protected address; use a cloned folder or load the file in the browser instead.

## For authors

See [CONTRIBUTING.md](CONTRIBUTING.md) ([Deutsch](CONTRIBUTING.de.md)): fill in one file, check it with one command, open a pull request. You can also host the
file yourself and give administrators its address; you do not need this directory for that.

## Reporting a problem

Open an issue here if an entry is wrong, misleading or harmful. Report security holes in a function to its author. Maintainers can mark a version as
`withdrawn`: OMP then refuses to import it and shows a warning where it is installed, as soon as the administrator reloads the source. OMP
never stops or removes anything by itself.

## Contents

| Path | Content |
| --- | --- |
| `functions/<id>.json` | one entry per function |
| `template.json` | starting point for a new entry |
| `schema/function-entry.schema.json` | help for editors (completion, explanations) |
| `.github/workflows/check.yml` | check of pull requests |
| `.github/workflows/publish.yml` | builds `index.json` and a page and publishes them with GitHub Pages |

The tool `omp-directory` is part of the OMP repository (`functiondirectory/`) and applies the same rules as OMP itself.

## For maintainers

- The check runs without secrets and with read access only. Read each new entry before merging: does the pull request come from the author of the
  project, or is `confirmedByAuthor` set to `false`? Does the id or name pretend to be somebody else's project? Do the requested permissions fit the purpose?
- Never edit a published version; add a new one or set `withdrawn`. The check enforces this.
- Protect the branch `main` (changes only by pull request with a successful check). Whoever can write to it decides what is offered to administrators.
