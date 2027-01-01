#!/bin/bash
# The steps that bring an image into a registry. release.yml uses them for a real release and for the rehearsal,
# so the rehearsal practises the same commands with a registry that lives only as long as its job.
#
#   release.sh upload <image>                   builds for amd64 and arm64, uploads without a name, prints the fingerprint
#   release.sh check <image> <digest>           both systems, their lists of parts and their proofs are there
#   release.sh name <image> <digest> <tag>...   gives the uploaded image its names, for example 0.1.0, 0.1 and latest
#
# An image is for example ghcr.io/7dedsins/almagest. upload needs the variables VERSION and COMMIT.
set -euo pipefail

command=$1
image=$2

# A fingerprint is "sha256:" and 64 letters and numbers.
fingerprint() {
	if ! grep -qxE 'sha256:[0-9a-f]{64}' <<< "$1"; then
		echo "not a fingerprint: $1" >&2
		return 1
	fi
}

case "$command" in
upload)
	# push-by-digest: the image is in the registry, but no name leads to it. Nobody gets it by accident before it is tested.
	docker buildx build --platform linux/amd64,linux/arm64 \
		--build-arg "VERSION=$VERSION" --build-arg "COMMIT=$COMMIT" \
		--provenance mode=max --sbom true --metadata-file /tmp/metadata.json \
		--output "type=image,name=$image,push-by-digest=true,name-canonical=true,push=true" . >&2
	digest=$(jq -er '."containerimage.digest"' /tmp/metadata.json)
	fingerprint "$digest"
	echo "$digest"
	;;
check)
	digest=$3
	fingerprint "$digest"
	list=$(docker buildx imagetools inspect --raw "$image@$digest")

	for arch in amd64 arm64; do
		one=$(jq -er --arg arch "$arch" '.manifests[] | select(.platform.os == "linux" and .platform.architecture == $arch) | .digest' <<< "$list")
		# The list of parts and the proof of the build are saved together, in an entry that points to its image.
		extra=$(jq -er --arg one "$one" '.manifests[] | select(.annotations["vnd.docker.reference.digest"] == $one) | .digest' <<< "$list")
		kinds=$(docker buildx imagetools inspect --raw "$image@$extra" | jq -r '.layers[].annotations["in-toto.io/predicate-type"]')
		grep -q '^https://spdx.dev/Document' <<< "$kinds"
		grep -q '^https://slsa.dev/provenance/' <<< "$kinds"
		size=$(docker buildx imagetools inspect --raw "$image@$one" | jq '[.layers[].size] | add / 1e6 | floor')
		echo "- linux/$arch: $size MB, with its list of parts and its proof"
	done
	;;
name)
	digest=$3
	fingerprint "$digest"

	for tag in "${@:4}"; do
		docker buildx imagetools create --tag "$image:$tag" "$image@$digest" >&2
		# The name must lead to exactly the image that was tested.
		found=$(docker buildx imagetools inspect --format '{{json .Manifest}}' "$image:$tag" | jq -er .digest)

		if [ "$found" != "$digest" ]; then
			echo "$image:$tag is $found, want $digest" >&2
			exit 1
		fi

		echo "- $image:$tag"
	done
	;;
*)
	echo "unknown command: $command" >&2
	exit 2
	;;
esac
