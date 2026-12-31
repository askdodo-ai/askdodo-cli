# Third-party notices

The catalog interpretation, privacy checks, and pricing logic in
`internal/catalog/`, `internal/image/`, and `internal/speech/` draw on the
following Askdodo Skills scripts at
[commit 314dcbc491d15cd8caf3cddf0aa007f18a7ad3db](https://github.com/askdodo-ai/askdodo-skills/tree/314dcbc491d15cd8caf3cddf0aa007f18a7ad3db),
reviewed on December 30–31, 2026.

- [`video_cost.py`](https://github.com/askdodo-ai/askdodo-skills/blob/314dcbc491d15cd8caf3cddf0aa007f18a7ad3db/skills/askdodo-video-cost/scripts/video_cost.py)
- [`route_text.py`](https://github.com/askdodo-ai/askdodo-skills/blob/314dcbc491d15cd8caf3cddf0aa007f18a7ad3db/skills/askdodo-text-routing/scripts/route_text.py)
- [`inspect_privacy.py`](https://github.com/askdodo-ai/askdodo-skills/blob/314dcbc491d15cd8caf3cddf0aa007f18a7ad3db/skills/askdodo-privacy/scripts/inspect_privacy.py)
- [`image_cost.py`](https://github.com/askdodo-ai/askdodo-skills/blob/314dcbc491d15cd8caf3cddf0aa007f18a7ad3db/skills/askdodo-image-generation/scripts/image_cost.py), including exact image-row/count/unit checks in `internal/image/`.
- [`audio_cost.py`](https://github.com/askdodo-ai/askdodo-skills/blob/314dcbc491d15cd8caf3cddf0aa007f18a7ad3db/skills/askdodo-audio/scripts/audio_cost.py), including billing-step/minimum/rounding and per-request microUSD calculations used by `internal/speech/` and audio catalog estimates.

Strict reference-media and pricing validation also adapt the local AskDodo
Examples `seedance-cost/seedance_cost.py`. Its retained notice traces the reused
logic to [Askdodo Skills video_cost.py at commit b00137b69c60d447dc283987aaaaf311dac3ad2b](https://github.com/askdodo-ai/askdodo-skills/blob/b00137b69c60d447dc283987aaaaf311dac3ad2b/skills/askdodo-video-cost/scripts/video_cost.py),
retrieved on December 30, 2026, under the same MIT license reproduced below.

This notice applies to the reused material. It does not grant a license to the
entire CLI project or to unrelated material in the examples repository.

```text
MIT License

Copyright (c) 2026 Askdodo contributors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## urfave/cli

The Go command parser uses [urfave/cli v3.6.1](https://github.com/urfave/cli/tree/v3.6.1).
The following license is reproduced from that version's `LICENSE` in the Go
module cache, checked on December 30, 2026.

```text
MIT License

Copyright (c) 2023 urfave/cli maintainers

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

## Go runtime and standard library

Native executables include the Go runtime and standard-library components from
[Go 1.26.7](https://github.com/golang/go/tree/go1.26.7). The following notice is
reproduced from that toolchain's `LICENSE`. It applies to those Go components,
not to unrelated AskDodo CLI source.

```text
Copyright 2009 The Go Authors.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
   * Neither the name of Google LLC nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.

THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
"AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
(INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
```
