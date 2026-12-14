# Homebrew formula for disk-surface-scan.
#
# This repository is the tap. After it is on GitHub:
#
#   brew tap klpst/disk-surface-scan https://github.com/klpst/disk-surface-scan
#   brew trust --formula klpst/disk-surface-scan/disk-surface-scan
#   brew install --HEAD disk-surface-scan
#
# `brew tap klpst/disk-surface-scan` with no URL looks for
# github.com/klpst/homebrew-disk-surface-scan, which is a different repository.
# A separate tap repo is not required when the URL above is used.
#
# There is no stable tarball until a tag exists, so a normal `brew install`
# (without --HEAD) cannot work yet. After tagging v0.1.0, add the url and
# sha256 lines documented in the README, above `head`.

class DiskSurfaceScan < Formula
  desc "Per-block disk surface scanner with a latency map"
  homepage "https://github.com/klpst/disk-surface-scan"
  license "MIT"
  head "https://github.com/klpst/disk-surface-scan.git", branch: "main"

  depends_on "go" => :build
  depends_on :macos

  def install
    ldflags = "-s -w -X github.com/klpst/disk-surface-scan/internal/cli.Version=#{version}"
    system "go", "build", *std_go_args(ldflags: ldflags), "./cmd/disk-surface-scan"
  end

  def caveats
    <<~EOS
      Until a tagged release is added to this formula, install with:
        brew install --HEAD disk-surface-scan

      The binary lives in Homebrew's prefix. Scans of a raw disk need sudo.
      Read the safety section in the README before using erase.
    EOS
  end

  test do
    assert_match "disk-surface-scan", shell_output("#{bin}/disk-surface-scan version")
  end
end
