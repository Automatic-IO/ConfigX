#!/usr/bin/env bash
# Build locally without credentials. Only the GitHub draft job can publish assets.
set -euo pipefail
export LC_ALL=C TZ=UTC
umask 022
cd "$(dirname "$0")/.."

fail() { echo "Release error: $*" >&2; exit 1; }
[[ $(uname -sm) == 'Linux x86_64' ]] || fail "use a Linux amd64 builder for the executable checks"
revision=$(git rev-parse HEAD)
epoch=$(git show -s --format=%ct HEAD)
version=${1:-}
if [[ $version == --preview ]]; then
    version="preview-${revision:0:12}"
else
    number='(0|[1-9][0-9]*)'
    [[ $version =~ ^v$number\.$number\.$number$ ]] || fail 'supply TAG=vX.Y.Z or use task release:preview'
    [[ $(git rev-parse --verify "refs/tags/$version^{commit}") == "$revision" ]] || fail "$version must point to HEAD"
fi
clean() {
    local status
    status=$(git status --porcelain --untracked-files=normal)
    [[ -z $status ]] || fail "a clean checkout is required"
}
clean
private=$(git ls-files -- '.env*' '*/.env*' '*.iso' '*.qcow2' '*.pem' '*.key' \
    'user-data*' '*/user-data*' 'autoinstall.yaml' '*/autoinstall.yaml' '*.log' '.configx-*' ':(exclude)examples/.env.example')
[[ -z $private ]] || fail "review private or local files in the Git index before packaging"
out="$PWD/dist/$version"
[[ ! -e $out && ! -L $out ]] || fail "$out already exists, move it aside before rebuilding"
mkdir -p dist
work=$(mktemp -d "$PWD/dist/.build-XXXXXXXX")
trap 'rm -rf -- "$work"' EXIT
base="configx-$version"
bundle="${base}-linux-amd64"
stage="$work/$bundle"
assets="$work/assets"
mkdir -p "$stage/docs/releases" "$stage/examples" "$assets"

export GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=0 GOWORK=off
go build -mod=readonly -trimpath -buildvcs=true -o "$stage/configx" ./cmd/configx
go version -m "$stage/configx" > "$work/build"
grep -Fq "vcs.revision=$revision" "$work/build" || fail "incorrect build revision"
grep -Fq 'vcs.modified=false' "$work/build" || fail "dirty build"
cp LICENSE README.md "$stage/"
cp docs/release-*.md "$stage/docs/"
cp docs/releases/*.md "$stage/docs/releases/"
cp examples/{.env.example,autoinstall.template.yaml,config.schema.json,autoinstall.schema.json} "$stage/examples/"
cp profiles/schemas.lock.json "$stage/"
mkdir "$stage/notices"
cp docs/notices/{cloud-init,subiquity}-LICENSE "$stage/notices/"
cp "$(go env GOROOT)/LICENSE" "$stage/notices/Go-LICENSE"
go list -mod=readonly -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}@{{.Version}}{{"\t"}}{{.Dir}}{{end}}{{end}}' ./cmd/configx |
    sort -u > "$work/modules"
while IFS=$'\t' read -r module dir; do
    [[ -n $module ]] || continue
    license="$dir/LICENSE"
    [[ -f $license ]] || license="$dir/LICENSE.txt"
    [[ -f $license ]] || fail "missing license for $module"
    printf '\n===== %s =====\n' "$module"
    cat "$license"
    if [[ -f $dir/NOTICE ]]; then
        printf '\n'
        cat "$dir/NOTICE"
    fi
done < "$work/modules" > "$stage/notices/Go-modules.txt"
[[ -s $stage/notices/Go-modules.txt ]] || fail "empty dependency notices"
printf 'Commit %s\nToolchain %s\n' "$revision" "$(go env GOVERSION)" > "$stage/BUILD.txt"

# Include committed sources only. Never copy the local workspace recursively.
git archive --format=tar --prefix="$base-source/" "$revision" |
    gzip -n > "$assets/$base-source.tar.gz"
tar --sort=name --mtime="@$epoch" --owner=0 --group=0 --numeric-owner \
    --mode='u+rwX,go+rX,go-w' -C "$work" -cf - "$bundle" |
    gzip -n > "$assets/$bundle.tar.gz"
(
    cd "$assets"
    sha256sum -- *.tar.gz > SHA256SUMS
    sha256sum --strict -c SHA256SUMS
)
mkdir "$work/test"
tar -xzf "$assets/$bundle.tar.gz" -C "$work/test"
tar -xzf "$assets/$base-source.tar.gz" -C "$work/test"
cmp go.mod "$work/test/$base-source/go.mod"
cmp "$stage/configx" "$work/test/$bundle/configx"
(
    cd "$work/test/$bundle"
    [[ -x configx && -s LICENSE && -s notices/Go-modules.txt ]]
    if [[ $version == v* ]]; then
        [[ $(./configx version) == "ConfigX $version" ]] || fail "tag and binary version differ"
    fi
    ./configx version
    ./configx list profiles
    ./configx completion bash | bash -n
    ./configx validate template examples/autoinstall.template.yaml
    ./configx export env examples/autoinstall.template.yaml -o .env.example
    ./configx create config -p ubuntu-autoinstall --non-interactive --set 'user-data={"hostname":"release-smoke"}'
    ./configx validate config autoinstall.yaml --ready
    ./configx export nocloud autoinstall.yaml -o seed
    test -s seed/user-data && test -s seed/meta-data || fail "incomplete NoCloud seed"
)
clean
[[ $(git rev-parse HEAD) == "$revision" ]] || fail "HEAD changed while packaging"
mv -T "$assets" "$out"
echo "Verified packages in $out"
