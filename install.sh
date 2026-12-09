#!/bin/sh
# Instala o gochattw a partir do último release do GitHub.
#
#   curl -fsSL https://raw.githubusercontent.com/ATT-Community/gochattw/main/install.sh | sh
#
# Variáveis opcionais:
#   GOCHATTW_VERSION=v1.5.0   instala uma versão específica
#   GOCHATTW_BIN=$HOME/.local/bin  diretório de destino
set -eu

repo="ATT-Community/gochattw"
binary="gochattw"

die() {
	printf 'erro: %s\n' "$*" >&2
	exit 1
}

need() {
	command -v "$1" >/dev/null 2>&1 || die "preciso de '$1' para continuar"
}

need uname
need curl
need tar

os=$(uname -s)
case "$os" in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) die "sistema não suportado por este script: $os (baixe o zip manualmente em https://github.com/$repo/releases)" ;;
esac

arch=$(uname -m)
case "$arch" in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) die "arquitetura não suportada: $arch" ;;
esac

tag=${GOCHATTW_VERSION:-}
if [ -z "$tag" ]; then
	need sed
	tag=$(curl -fsSL "https://api.github.com/repos/$repo/releases/latest" |
		sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n 1)
	[ -n "$tag" ] || die "não consegui descobrir a última versão (API do GitHub limitou?)"
fi
version=${tag#v}

file="${binary}_${version}_${os}_${arch}.tar.gz"
url="https://github.com/$repo/releases/download/$tag/$file"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM

printf 'baixando %s\n' "$url"
curl -fsSL "$url" -o "$tmp/$file" || die "falhou o download de $url"
tar -xzf "$tmp/$file" -C "$tmp" || die "arquivo inválido: $file"
[ -f "$tmp/$binary" ] || die "binário não encontrado dentro do arquivo"

dest=${GOCHATTW_BIN:-}
if [ -z "$dest" ]; then
	if [ -w /usr/local/bin ]; then
		dest=/usr/local/bin
	else
		dest="$HOME/.local/bin"
		mkdir -p "$dest"
	fi
fi

chmod +x "$tmp/$binary"
mv "$tmp/$binary" "$dest/$binary" 2>/dev/null || {
	need sudo
	sudo mv "$tmp/$binary" "$dest/$binary"
}

printf 'gochattw %s instalado em %s/%s\n' "$version" "$dest" "$binary"

case ":${PATH}:" in
*":$dest:"*) ;;
*)
	printf '\natenção: %s não está no PATH. adicione ao seu ~/.profile:\n' "$dest"
	printf '  export PATH="%s:$PATH"\n' "$dest"
	;;
esac

printf '\npróximo passo:\n  %s auth\n' "$binary"
