# Publishing a function directory

*[Deutsch](VERZEICHNIS-VEROEFFENTLICHEN.md)*. For the maintainers of a public, company or private directory. The complete content is in
[`deploy/function-directory/`](../../deploy/function-directory/README.md).

## Public, through GitHub (free)

Requirement: the state of OpenMediaPlatform that contains the folder `functiondirectory/` has been pushed to GitHub; the workflows fetch the check tool from there.

1. Create an empty **public** repository on GitHub, any name. (On the free plan GitHub Pages is only available for public repositories.)
2. In it choose **Settings › Pages › Build and deployment › Source: GitHub Actions**, so that the first run can publish.
3. Copy the content (including the hidden folder `.github`) and push it:
   ```
   git clone https://github.com/<owner>/<repository>.git && cd <repository>
   cp -r <openmediaplatform>/deploy/function-directory/. .
   git add -A && git commit -m "Function directory" && git push origin HEAD:main
   ```
4. Choose a licence for the entries and add it as `LICENSE`. It covers only the descriptions, not the functions.
5. Under **Settings › Branches** protect the branch `main`: pull request required, the check `check` must pass.
6. After the run "Publish directory" there is `https://<owner>.github.io/<repository>/index.json`. Add this address as a source in OMP, or preset it on the
   orchestrator with `OMP_FUNCTION_DIRECTORIES`.

The examples supplied carry `confirmedByAuthor: false`. Ask the author whether they want to be listed before you publish.

## Own web server, company network or no internet

```
cd functiondirectory && go build -o omp-directory ./cmd/omp-directory
./omp-directory check -online <folder>              # -internal for image registries in your own network
./omp-directory build -o <web folder> <folder>      # index.json and index.html, any web server
./omp-directory pack  -o <usb folder> <folder>      # plus the images, for sites without internet
```

Passing on the images is subject to their authors' licences (e.g. a source offer for GPL); `pack` writes them to `NOTICE.txt`.
