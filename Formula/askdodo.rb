class Askdodo < Formula
  desc "AskDodo model discovery, cost estimates, and explicit AI requests"
  homepage "https://github.com/askdodo-ai/askdodo-cli"
  version "1.0.0"

  on_macos do
    on_arm do
      url "https://github.com/askdodo-ai/askdodo-cli/releases/download/v1.0.0/askdodo_1.0.0_darwin_arm64.tar.gz"
      sha256 "9b16b36e2a5afe5293e43ffb9a794aeccda52c1e696fd21186089ed80ee96690"
    end
    on_intel do
      url "https://github.com/askdodo-ai/askdodo-cli/releases/download/v1.0.0/askdodo_1.0.0_darwin_amd64.tar.gz"
      sha256 "f929fb604665cdfc4f9a6a46b0ea03669668362e93aa0624d220674ae6ff0e23"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/askdodo-ai/askdodo-cli/releases/download/v1.0.0/askdodo_1.0.0_linux_arm64.tar.gz"
      sha256 "798f06500190fe19cba6e6e223cf680dfd1e8eaf178f3524ce1fe3037978def0"
    end
    on_intel do
      url "https://github.com/askdodo-ai/askdodo-cli/releases/download/v1.0.0/askdodo_1.0.0_linux_amd64.tar.gz"
      sha256 "c8cfe4c86910e3326572d59ad77d5b7609adb0d54b982c0f5511f098a5d22b78"
    end
  end

  def install
    bin.install "askdodo"
    generate_completions_from_executable(bin/"askdodo", "completion",
                                         shells: [:bash, :zsh, :fish])
  end
end
