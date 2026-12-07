Automated update of the vendored k9s to **v0.60.0** ([run](https://github.com/twoojoo/kubeon/actions/runs/47874521179)).

| step | result |
|---|---|
| re-vendor + kubeon patches/overlays | ✅ passed |
| build + vet | ✅ passed |
| unit tests | ✅ passed |
| kind integration + UI tests | ✅ passed |

Before merging: read the commits below, check the UI screenshots artifact, and
re-run `make test-int` locally if anything looks risky.

# k9s upstream: v0.51.0 → v0.60.0

Vendored `v0.51.0` (`558caafe7ba0`) · target `v0.60.0` (`04f008ac9822`) · 178 upstream commits.

✅ **Looks safe**: patches apply cleanly and no API kubeon uses changed incompatibly.

| check | result |
|---|---|
| kubeon patches (file by file, no fuzz) | 3 clean · 0 already upstream · 0 fuzzy · 0 conflicts |
| incompatible API changes | **0 affecting kubeon** · 15 elsewhere |
| overlay files changed upstream | 0 |

## kubeon patches

| patch | file | status |
|---|---|---|
| `kubeon-fixes.patch` | `dao/pod.go` | ✅ applies cleanly |
| `kubeon-fixes.patch` | `model/helpers.go` | ✅ applies cleanly |
| `kubeon-fixes.patch` | `model/tree.go` | ✅ applies cleanly |

## API changes

Incompatible changes reported by [apidiff](https://pkg.go.dev/golang.org/x/exp/cmd/apidiff) between the vendored and the target packages.

### Affecting kubeon (0)

_None._

<details><summary>Other incompatible changes (15): not used by kubeon</summary>

| package | symbol | change |
|---|---|---|
| `dao` | `(*Node).CountPods` | removed |
| `dao` | `(*Node).GetPods` | removed |
| `model1` | `(*RowEvent).Diff` | changed from func(RowEvent, int) bool to func(*RowEvent, int) bool |
| `model1` | `(*RowEvents).Add` | changed from func(RowEvent) to func(*RowEvent) |
| `model1` | `(*RowEvents).Delete` | removed |
| `model1` | `(*RowEvents).Set` | changed from func(int, RowEvent) to func(int, *RowEvent) |
| `model1` | `(*RowEvents).Sort` | changed from func(string, int, bool, bool, bool, bool) to func(string, int, bool, bool, bool, bool, bool) |
| `model1` | `(*RowEvents).Upsert` | changed from func(RowEvent) to func(*RowEvent) |
| `model1` | `(*TableData).AddRow` | changed from func(RowEvent) to func(*RowEvent) |
| `model1` | `(*TableData).SetRow` | changed from func(int, RowEvent) to func(int, *RowEvent) |
| `model1` | `RowEvent.Clone` | removed |
| `model1` | `RowEvent.Customize` | removed |
| `model1` | `RowEvent.Diff` | removed |
| `model1` | `RowEvent.ExtractHeaderLabels` | removed |
| `model1` | `RowEvent.Labelize` | removed |

</details>

## Releases

### [v0.60.0](https://github.com/derailed/k9s/releases/tag/v0.60.0) — 2026-12-06

<details><summary>release notes</summary>

<img src="https://raw.githubusercontent.com/derailed/k9s/master/assets/k9s.png" align="center" width="800" height="auto"/>

# Release v0.60.0

## Notes

Thank you to all that contributed with flushing out issues and enhancements for K9s!

Heartfelt recognition and major Thank You! to `Ümüt Özalp` for his efforts and care for this project: addressing issues, creating
and managing fixes, triage on slack, ... Be sure to thank him every chance you get!

I'll try to mark some of these issues as fixed. But if you don't mind grab the latest rev
and see if we're happier with some of the fixes!
If you've filed an issue please help me verify and close.

Your support, kindness and awesome suggestions to make K9s better are, as ever, very much noted and appreciated!
Also big thanks to all that have allocated their own time to help others on both slack and on this repo!!

As you may know, K9s is not pimped out by big corporations with deep pockets, thus if you feel K9s is helping in your Kubernetes journey, please consider joining our [sponsorship program](https://github.com/sponsors/derailed) and/or make some noise on social! [@kitesurfer](https://twitter.com/kitesurfer)

On Slack? Please join us [K9slackers](https://join.slack.com/t/k9sers/shared_invite/zt-3360a389v-ElLHrb0Dp1kAXqYUItSAFA)

---

## ♫ Sounds Behind The Release ♭

* [Aprieta - Vincen Garcia](https://www.youtube.com/watch?v=ldQ6hpg9BD0)
* [Riviera Paradise - Stevie Ray Vaughan](https://www.youtube.com/watch?v=3c_8VUL5jks)
* [The Heart That Never Waits - Joe Bonamassa](https://www.youtube.com/watch?v=AnLTOsikbkM)

---

## Help out if you can...

Sponsorships are dropping at an alarming rate which puts this project in the red. This is becoming a concern and sad not to mention unsustainable ;( If you dig `k9s` and want to help the project, please consider `paying it forward!` and don't become just another `satisfied, non paying customer!`. K9s does take a lot of my `free` time to maintain, enhance and keep the light on. Many cool ideas are making it straight to the `freezer` as I just can't budget them in.
I know many of you work for big corporations, so please put in the word/work and have them help us out via sponsorships or other means.

Thank you!

---

## A Word From Our Sponsors...

To all the good folks and orgs below that opted to `pay it forward` and join our sponsorship program, I salute you!!

* [Idrees Faiq](https://github.com/halfriced)
* [topotynn](https://github.com/topotynn)
* [ha17](https://github.com/ha17)
* [Burgy Benjamin](https://github.com/bburgy)
* [gmueller2000privat](https://github.com/gmueller2000privat)
* [Håkon](https://github.com/Hakonslie)
* [Ivan Stana](https://github.com/adonm)
* [Adon Metcalfe](https://github.com/leejones)
* [Steffen Gebert](https://github.com/StephenKing)
* [Alexander Block](https://github.com/codablock)
* [Anthony DeChiaro](https://github.com/taintedkernel)
* [SAP](https://github.com/SAP) ❤️
* [Rob Owens](https://github.com/NachoxMacho)
* [Dalton Hubble](https://github.com/dghubble)
* [Kirill Morozov](https://github.com/kirillmorozov)
* [Bryce F](https://github.com/bryceforsm)
* [Maarten Vanden Branden](https://github.com/firefixmaarten)
* [Edgar Isajanyan](https://github.com/LookBehind)
* [Marcel Bader](https://github.com/Z01d-b3rg)
* [ISM Fantasy Game](https://github.com/ismfg)

> Sponsorship cancellations since the last release: **21!** 🥹

---

## Contributed PRs

Please be sure to give `Big Thanks!` and `ATTA Girls/Boys!` to all the fine contributors for making K9s better for all of us!!

* [#4444](https://github.com/derailed/k9s/pull/4444) fix(skins): validate table, xray, yaml and logs skin sections
* [#4443](https://github.com/derailed/k9s/pull/4443) fix(skins): drop stray colon from addColor in skin schema
* [#4436](https://github.com/derailed/k9s/pull/4436) fix(cmd): reject label selectors with blank key or value
* [#4433](https://github.com/derailed/k9s/pull/4433) docs: remove top-level noIcons from README config example
* [#4434](https://github.com/derailed/k9s/pull/4434) Fix SemVer.IsCurrent comparison of multi-part versions
* [#4426](https://github.com/derailed/k9s/pull/4426) feat(skins): add 911 (992.2) Precision Night Cockpit skin
* [#4403](https://github.com/derailed/k9s/pull/4403) fix: check memory chart lookup in pulse
* [#4391](https://github.com/derailed/k9s/pull/4391) fix(watch): read from api server when informer cache is not synced
* [#4389](https://github.com/derailed/k9s/pull/4389) docs: fix typos in scale-daemonsets plugin comment
* [#4380](https://github.com/derailed/k9s/pull/4380) docs: clarify fuzzy filtering in command mode
* [#4373](https://github.com/derailed/k9s/pull/4373) ci: add manual workflow to retag docker image (#4373)
* [#4371](https://github.com/derailed/k9s/pull/4371) fix(render): only read column attributes after the | separator
* [#4370](https://github.com/derailed/k9s/pull/4370) perf(dao): count node pods once per refresh
* [#4369](https://github.com/derailed/k9s/pull/4369) fix(docker): tag release images with both the version and latest
* [#4360](https://github.com/derailed/k9s/pull/4360) fix(cmd): accept -l label flag in command line
* [#4359](https://github.com/derailed/k9s/pull/4359) fix(custom_jump): Chain context functions instead of overwriting
* [#4358](https://github.com/derailed/k9s/pull/4358) fix(model): keep the case of command and filter history
* [#4356](https://github.com/derailed/k9s/pull/4356) fix(cmd): keep the -f flag when a command line is rebuilt
* [#4355](https://github.com/derailed/k9s/pull/4355) feat: add plugin to scale daemonsets
* [#4346](https://github.com/derailed/k9s/pull/4346) fix(view): keep the dump dir's case when saving a table
* [#4340](https://github.com/derailed/k9s/pull/4340) fix(stale): update stale issue and PR thresholds to 180 days for staleness and 30 days for closure
* [#4334](https://github.com/derailed/k9s/pull/4334) fix(rs,job): flag a ReplicaSet with missing pods and stop flagging finished par

</details>

## Commits touching vendored packages

43 of 178 commits:

- [`1c5b76a`](https://github.com/derailed/k9s/commit/1c5b76a717818d2f4e3826baf90785ffccbc1e2f) fix(skins): validate table, xray, yaml and logs skin sections (#4444) (Arnab Dutta, 2026-12-04)
- [`762472f`](https://github.com/derailed/k9s/commit/762472f0a12d4e1781396715a479a16dd5728e38) fix(skins): drop stray colon from addColor in skin schema (#4443) (Arnab Dutta, 2026-12-03)
- [`a54dd89`](https://github.com/derailed/k9s/commit/a54dd89573168e82e0746048ffbce06221941f49) fix(cmd): reject label selectors with blank key or value (#4436) (T Mohan Aditya, 2026-12-01)
- [`7b564d0`](https://github.com/derailed/k9s/commit/7b564d0e301e4997a62161b8f8fd3e782b2ebecc) Fix SemVer.IsCurrent comparison of multi-part versions (#4434) (T Mohan Aditya, 2026-11-30)
- [`617476c`](https://github.com/derailed/k9s/commit/617476cfc0673be026fba339e2c204e22d505e53) fix(watch): read from api server when informer cache is not synced (#4391) (Ümüt Özalp, 2026-11-18)
- [`9fb373d`](https://github.com/derailed/k9s/commit/9fb373d3acc861e762218fad06449409069a733e) fix(client): report the K9s version in the Kubernetes User-Agent (#4300) (David Gamero, 2026-11-12)
- [`3a2e933`](https://github.com/derailed/k9s/commit/3a2e9334575db09291ae8e6037986d2fad72e108) fix(render): only read column attributes after the | separator (#4371) (yash, 2026-11-10)
- [`f1673d3`](https://github.com/derailed/k9s/commit/f1673d3ea5d4015bd5a433aa96d4e25605c718cd) perf(dao): count node pods once per refresh (#4370) (Wei-Lun Li, 2026-11-10)
- [`34e44a8`](https://github.com/derailed/k9s/commit/34e44a86e328858d674afafb71d8a83d8d9d5298) feat(pods): show the pinned node for pending DaemonSet pods (#4307) (lirons-legit, 2026-11-05)
- [`fea247d`](https://github.com/derailed/k9s/commit/fea247d9f57f1095c1bc737f1c420d2cfcad6f9a) fix(cmd): accept -l label flag in command line (#4360) (Ümüt Özalp, 2026-11-03)
- [`2ea684c`](https://github.com/derailed/k9s/commit/2ea684ce8976d75d0302870c0117bb9a288424fa) fix(model): keep the case of command and filter history (#4358) (nk-batman21, 2026-11-04)
- [`371cfb4`](https://github.com/derailed/k9s/commit/371cfb4db5537fdb8841c8085f15c442efe22c7a) fix(cmd): keep the -f flag when a command line is rebuilt (#4356) (Wei-Lun Li, 2026-11-04)
- [`e20d5eb`](https://github.com/derailed/k9s/commit/e20d5eb66b5f4206b50acd5f4b944aaa3cf804bd) fix(client): use the core group for ReplicationControllers so they can be scaled (#4326) (Ricardo Ferreira, 2026-10-27)
- [`373c076`](https://github.com/derailed/k9s/commit/373c0761de7de92bc4797ae92acbef216a25882f) fix(dp): flag a deployment whose pods were never created (#4332) (kevin, 2026-10-26)
- [`a4b712e`](https://github.com/derailed/k9s/commit/a4b712e89a9131f4e8423774ae28dd49662d4a61) fix(rs,job): flag a ReplicaSet with missing pods and stop flagging finished parallel jobs (#4334) (Ümüt Özalp, 2026-10-26)
- [`6e1dc51`](https://github.com/derailed/k9s/commit/6e1dc5184c01d447b15784e5d6fa902670572b50) fix(pdb): flag unhealthy PDBs for percent minAvailable and maxUnavailable (#4323) (kevin, 2026-10-26)
- [`ac1bcc6`](https://github.com/derailed/k9s/commit/ac1bcc620cb153a647160c68bc4886f47dee4391) fix(pod): don't report Init:N/M for a started sidecar that is not ready (#4311) (kevin, 2026-10-23)
- [`c023c9d`](https://github.com/derailed/k9s/commit/c023c9dd97e63f5c02eab278527376ed533ff3ce) fix(pod): show SchedulingGated for pods held by scheduling gates (#4313) (kevin, 2026-10-23)
- [`e51ac53`](https://github.com/derailed/k9s/commit/e51ac53cb4c3a9a96666297581d309792f8faf8c) fix(config): release the aliases lock when an aliases file fails to parse (#4318) (Spicy Shark, 2026-10-20)
- [`31f772a`](https://github.com/derailed/k9s/commit/31f772a97a40097afdeb5c235edc8a52504bdb83) fix(model1): don't panic sorting a capacity column holding n/a or other text (#4309) (kevin, 2026-10-21)
- [`aeecafa`](https://github.com/derailed/k9s/commit/aeecafaadcc41596dae517616eed71bdc98ff000) stash timestamp on rows for stable AGE column sorting (#4012) (Ümüt Özalp, 2026-10-17)
- [`24a0dfa`](https://github.com/derailed/k9s/commit/24a0dfa2e4078bed6aa1b4896a602aea70500779) Add configurable context logo (#4056) (Mattias Sjölinder, 2026-10-14)
- [`7e97f9a`](https://github.com/derailed/k9s/commit/7e97f9adf007b02341962feb7084c039595787dc) fix(config): plug file descriptor leak in SaveYAML (#4128) (Zeki Liu, 2026-10-08)
- [`edb1c48`](https://github.com/derailed/k9s/commit/edb1c488f7cb16b8025922bdeab90f726f31b312) fix: preserve case of label selectors in command prompt (#4276) (kevin, 2026-10-08)
- [`7064f96`](https://github.com/derailed/k9s/commit/7064f96f1e852e71efcb848a483a5b6d4b986f35) fix(tests): improve cancellation handling in log reading tests (#4270) (Ümüt Özalp, 2026-09-30)
- [`9ef1901`](https://github.com/derailed/k9s/commit/9ef1901ccc3ee791b0f08e3001dc8bad5e01fa55) fix(model1): batch delete with single reindex (#4253) (Ümüt Özalp, 2026-09-25)
- [`d44f6a4`](https://github.com/derailed/k9s/commit/d44f6a47b3f0c26f5091952c00118079b3e51548) chore: correct command parser naming (#4201) (ginavalent, 2026-09-18)
- [`7e31b29`](https://github.com/derailed/k9s/commit/7e31b293d60a24842896c73af709120b9ec65034) fix(lint): update golangci-lint version to v2.13 (#4197) (Ümüt Özalp, 2026-09-14)
- [`cb9a2f5`](https://github.com/derailed/k9s/commit/cb9a2f5c64bd9d5e2232b507dc5e2b0532b0bfbc) fix(dao): classify k8s.io resources from CRD discovery (#4148) (subotac, 2026-08-25)
- [`24cf462`](https://github.com/derailed/k9s/commit/24cf4628541eca9e2979ae7294e0e91578e8357a) test(dao): fix port forwarder test lint issues (#4188) (Ümüt Özalp, 2026-08-21)
- [`a46c900`](https://github.com/derailed/k9s/commit/a46c900dde10103ee81a703860da7843afd5728d) fix(schema): enhance conditional validation for plugin properties (#4187) (Ümüt Özalp, 2026-08-21)
- [`5a0e9ad`](https://github.com/derailed/k9s/commit/5a0e9adbaa72dee103e89d554c5481fd4bcfb1f0) fix(dao): allow port-forward with get verb on pods/portforward for K8s 1.31+ WebSocket path (#4147) (Beltagy, 2026-08-20)
- [`94bf53a`](https://github.com/derailed/k9s/commit/94bf53a2ceac1ac7bd9af3cbb23489682c789740) fix: sort wide columns (#4168) (Langning Zhang, 2026-08-20)
- [`fa36ed3`](https://github.com/derailed/k9s/commit/fa36ed34cf25b06d96ba416ed1ff23ad96ded372) fix(render): sort CR Age column by duration regardless of column name casing (#4181) (dl-stripe, 2026-08-19)
- [`477e2a6`](https://github.com/derailed/k9s/commit/477e2a606366c6363ec148c7ca8277e5c0203186) fix(secret): sort decoded keys (#3998) (Harald Nordgren, 2026-08-08)
- [`728b233`](https://github.com/derailed/k9s/commit/728b233c9ddec81b1ef6af6e7f3499556720a04d) fix(render): treat out-of-bounds array index in custom columns as missing value (#4068) (Ümüt Özalp, 2026-08-08)
- [`3473560`](https://github.com/derailed/k9s/commit/3473560d44926c645f9146948745923272fe71af) fix(jumps): implement client-side field selector for persistent volume claims (#4079) (Ümüt Özalp, 2026-08-07)
- [`7366f24`](https://github.com/derailed/k9s/commit/7366f24f3e7a9b009ae3702548f1ed2579d758d6) fix: apply text filter on top of fault filter (#4137) (Gautam R, 2026-07-25)
- [`3dbf465`](https://github.com/derailed/k9s/commit/3dbf465d9cbf4d67b547ae990391473917705579) fix: sort job duration as time (#4136) (Maurizio Pasquinelli, 2026-07-24)
- [`9c94d67`](https://github.com/derailed/k9s/commit/9c94d679af43c7aabe8f92c996f976b23e78066e) fix(sort): satisfy strict-weak-ordering for duration/capacity columns (#4070) (SEONGHYUN HONG, 2026-06-21)
- [`fdb8fc4`](https://github.com/derailed/k9s/commit/fdb8fc4a0f4285a764178f94af2acfc36e4d7586) fix(render): CRD LABELS column always renders empty (#4072) (SEONGHYUN HONG, 2026-06-20)
- [`aef0149`](https://github.com/derailed/k9s/commit/aef01494d3ce93d4004b2fd591d582a29cdba52c) fix(config): add portForwardAddress json tag and shellPod.hostPathVolume schema (#4041) (Alexander Schaber, 2026-06-12)
- [`0268157`](https://github.com/derailed/k9s/commit/02681574302194f88f49931707acfbc51ba186cd) fix(dao): increase log channel buffer and add drop counter (#3978) (Sebastien Tardif, 2026-06-10)

## Changes per package

| package | files | + | − |
|---|---:|---:|---:|
| `client` | 2 | 16 | 1 |
| `config` | 20 | 222 | 130 |
| `dao` | 8 | 134 | 67 |
| `watch` | 1 | 13 | 0 |
| `render` | 45 | 435 | 422 |
| `model` | 3 | 9 | 2 |
| `model1` | 4 | 120 | 62 |
| `view/cmd` | 4 | 21 | 21 |

<!-- verdict: ok -->
