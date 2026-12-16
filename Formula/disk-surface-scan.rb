# Homebrew formula for disk-surface-scan.
#
# This repository is the tap:
#
#   brew tap klpst/disk-surface-scan https://github.com/klpst/disk-surface-scan
#   brew trust --formula klpst/disk-surface-scan/disk-surface-scan
#   brew install disk-surface-scan
#
# `brew tap klpst/disk-surface-scan` with no URL looks for
# github.com/klpst/homebrew-disk-surface-scan, which is a different repository.
# A separate tap repo is not required when the URL above is used.
#
# `url` is the GitHub archive of tag v0.2.2. `sha256` is of that exact file,
# not of a locally created git archive. `head` remains so
# `brew install --HEAD` still builds main.

class DiskSurfaceScan < Formula
  desc "Per-block disk surface scanner with a latency map"
  homepage "https://github.com/klpst/disk-surface-scan"
  url "https://github.com/klpst/disk-surface-scan/archive/refs/tags/v0.2.2.tar.gz"
  sha256 "25e00e43d073e20c01102d44a9c3830d167197fc7eceba52eb835069cbdddf86"
  license "MIT"
  head "https://github.com/klpst/disk-surface-scan.git", branch: "main"

  depends_on "go" => :build
  depends_on :macos

  def install
    # Stable installs use the formula version (0.2.2). HEAD installs use
    # Homebrew's HEAD revision. Either way it is the formula version.
    ldflags = "-s -w -X github.com/klpst/disk-surface-scan/internal/cli.Version=#{version}"
    system "go", "build", *std_go_args(ldflags: ldflags), "./cmd/disk-surface-scan"
  end

  def caveats
    <<~EOS
      The binary lives in Homebrew's prefix. Scans of a raw disk need sudo.
      Read the safety section in the README before using erase.
    EOS
  end

  test do
    assert_match "disk-surface-scan", shell_output("#{bin}/disk-surface-scan version")
  end
end
