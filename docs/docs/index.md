# NodeHive Docs

NodeHive rents whole-GPU virtual machines that live on vetted, identity-verified
independent hosts. You get an Ubuntu 24.04 VM with a whole NVIDIA GPU passed
through — `ssh` in, run `nvidia-smi`, and it's all yours.

- **[Quickstart](quickstart.md)** — zero to SSH, usually under 5 minutes.
- **[SSH & fingerprints](ssh.md)** — connecting, verifying the host key, keepalives.
- **[Instance lifecycle](lifecycle.md)** — states, reboot, delete, what each badge means.
- **[Durability](durability.md)** — what happens to your disk, in plain words. Read this one.
- **[API reference](api.md)** — the customer `/v1` HTTP API.
- **[FAQ](faq.md)** — troubleshooting and common questions.

Everything here describes exactly what the platform does — no more. If a page
and reality ever disagree, email <hello@nodehive.io> and we'll fix whichever
one is wrong.
