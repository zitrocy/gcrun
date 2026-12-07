# Template for the zitrocy/homebrew-tap formula.
# scripts/release.sh substitutes {{VERSION}} and the sha256 placeholders from
# the release checksums, then copies the result to zitrocy/homebrew-tap when
# that repository exists and this token can push. A missing tap is a warning,
# not a failed release.
class Gcrun < Formula
  desc "Terminal UI and CLI for Google Cloud Run"
  homepage "https://github.com/zitrocy/gcrun"
  version "{{VERSION}}"
  license "MIT"

  on_macos do
    on_arm do
      url "https://github.com/zitrocy/gcrun/releases/download/v{{VERSION}}/gcrun-darwin-arm64"
      sha256 "{{SHA_DARWIN_ARM64}}"
    end
    on_intel do
      url "https://github.com/zitrocy/gcrun/releases/download/v{{VERSION}}/gcrun-darwin-amd64"
      sha256 "{{SHA_DARWIN_AMD64}}"
    end
  end

  on_linux do
    on_intel do
      url "https://github.com/zitrocy/gcrun/releases/download/v{{VERSION}}/gcrun-linux-amd64"
      sha256 "{{SHA_LINUX_AMD64}}"
    end
    on_arm do
      url "https://github.com/zitrocy/gcrun/releases/download/v{{VERSION}}/gcrun-linux-arm64"
      sha256 "{{SHA_LINUX_ARM64}}"
    end
  end

  def install
    bin.install Dir["gcrun-*"].first => "gcrun"
  end

  test do
    assert_match "v#{version}", shell_output("#{bin}/gcrun --version")
  end
end
