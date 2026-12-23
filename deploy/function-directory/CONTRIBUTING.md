# Listing your function

*[Deutsch](CONTRIBUTING.de.md)*

You need: a container image in a registry that can be read without login, and Go 1.26 for the check tool (or let the pull request check it for you).
Nobody has to run a server, and your function does not have to contain any OMP code.

## 1. Does the function fit?

- **With its own NMOS node** (`"contract": "nmos"`): it registers with an IS-04 registry, accepts IS-05 connections with MXL transport parameters, and
  ports, addresses, label and MXL path can be set by environment variables. Details:
  [Adding your own media function](https://github.com/infantilo/open-media-platform/blob/main/docs/funktionen/ADD-YOUR-OWN-FUNCTION.md).
- **With the OMP node contract** (`"contract": "omp"`): it uses the OMP node SDK. OMP starts it once as a test during the import.

## 2. Write the entry

```
alias omp-directory='go run github.com/infantilo/open-media-platform/functiondirectory/cmd/omp-directory@main'
omp-directory new my-function                       # writes my-function.json
omp-directory digest ghcr.io/me/my-function:1.0.0   # digest, architectures and size for the "image" block
```

Fill in the file. Editors that know JSON Schema explain each field. Important fields:

| Field | Meaning |
| --- | --- |
| `id` | permanent, unique, lower case; same as the file name |
| `licenses` | licence of the function **and** of the image as SPDX expressions; bundled libraries can make the image GPL |
| `image.digest` | the image that is started; the tag is only for people |
| `run` | how it is started, and at the same time **which permissions it asks for** |
| `run.env` | environment; OMP fills in placeholders such as `{{port}}`, `{{registryHost}}`, `{{mxlDomain}}`. Names starting with `OMP_` are reserved |

**Ask for as little as possible.** The administrator sees every permission before importing:

| Setting | What the administrator is asked to grant |
| --- | --- |
| `mxlAccess` | read and write all media flows of the machine |
| `hostNetwork` | reach everything the machine reaches, open any port |
| `contract: "omp"` | access keys of the platform |
| `mediaRead` | read the media folders |
| `gpu` | access to the graphics cards |
| `keepId`, `dataDir`, `extraPort` | user id of the service, own storage, a second port |

There is no field for other host folders, devices, capabilities or Podman options, and none is planned. If your function needs one, open an issue.

## 3. Check

```
omp-directory check -online my-function.json
```

These are the same rules OMP applies. To try it for real, load the file in OMP under **Administration › Function directory › Load file …** and import it.

## 4. Publish

- **In this directory:** put the file into `functions/` and open a pull request. The check runs automatically; after the merge the entry appears in the
  published directory.
- **On your own:** put the file on any HTTPS address (for example the raw view of a file in your repository) and give people the address. They add it in OMP
  as a source.

## New version, recall

- **New version:** insert it at the top of `versions` and leave the older ones as they are. Administrators see an update and decide themselves.
- **Recall:** add `"withdrawn": {"en": "reason"}` to the version. This is the only change allowed to a published version.
- **An image must stay available** under its digest for as long as the version is listed. Check that your registry does not clean up old images.

Please do not put personal data such as e-mail addresses into an entry.
