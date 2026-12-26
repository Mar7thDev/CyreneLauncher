package constant

const AppName = "Cyrene Launcher"

// === Launcher self-update ===
// Update detection reads releases from the main repo (open-sourced).
const LauncherGitUrl = "https://api.github.com/repos/Mar7thDev/CyreneLauncher/releases"
const LauncherFile = "cyrene-launcher.exe"

const TempUrl = "./temp"

// === Genshin launcher-runtime package ===
const GenshinServerGitUrl = "https://api.github.com/repos/PrliStrxs/ZGN-SR/releases"
const GenshinServerExpandedAssetsUrl = "https://github.com/PrliStrxs/ZGN-SR/releases/expanded_assets/genshin"
const GenshinServerReleaseTag = "genshin"
const GenshinServerAssetPrefix = "Columbina-GI-Release-launcher-runtime-"
const GenshinServerAssetSuffix = ".zip"
const GenshinServerStorageUrl = "./server-packages"
const GenshinServerBundleDir = "./server-packages/Columbina-GI"
const GenshinServerManifest = "./server-packages/Columbina-GI/cyrene-manifest.json"

// === March7thHoney proxy mode ===
//
// The patch is a Go-native HTTPS MITM proxy (pkg/patch-proxy) plus the embedded
// CyreneHook.dll. The proxy intercepts miHoYo-domain traffic and forwards it to
// the selected channel's server (DefaultPatchTargetURL when none is given).

// LocalTargetURL is shared by the launcher-managed test and production channels
// in frontend/src/stores/settingStore.ts.
const LocalTargetURL = "http://localhost:21000"

// Missing targets from older callers stay local; remote profiles pass their URL explicitly.
const DefaultPatchTargetURL = LocalTargetURL

// The two local channels run a launcher-managed March7thHoney server, each
// downloaded from GitHub into its own folder and started before the game.
// Both listen on LocalServerProbeAddr (LocalTargetURL).
const (
	LocalServerTestDir   = "./server"
	LocalServerTestExe   = "./server/March7thHoney.exe"
	LocalServerProdDir   = "./server_prod"
	LocalServerProdExe   = "./server_prod/March7thHoney.exe"
	LocalServerTestMode  = "test"
	LocalServerProdMode  = "prod"
	LocalServerPort      = 21000
	LocalServerProbeAddr = "127.0.0.1:21000"
)

// March7thHoney test uses ordinary releases and production uses prod-* prereleases.
const SourceHoneyTest = "honey_test"
const SourceHoneyProd = "honey_prod"

// The server packages are released on the open-source repository; the former
// Mar7thDev/March7thHoney-Public repository is no longer updated.
// per_page=100: prod-* prereleases sit beyond the API's default first page of 30.
const HoneyServerGitUrl = "https://api.github.com/repos/Mar7thDev/March7thHoney/releases?per_page=100"

// HoneyServerDownloadUrl is the download URL of a release asset (tag, asset). It does not count against the API request limit.
const HoneyServerDownloadUrl = "https://github.com/Mar7thDev/March7thHoney/releases/download/%s/%s"
const HoneyServerAsset = "win-x64.zip"
const HoneyServerExeName = "March7thHoney.exe"
const HoneyServerProdTagPrefix = "prod-"

// SourceGenshin is the downloadable Genshin server package source.
const SourceGenshin = "genshin"

const CurrentLauncherVersion = "1.3.1"

// === News module ===
//
// HoYoPlay (HYP) Game Content API — the current source the official Star Rail launcher uses.
// Returns banners + posts (公告/活动/资讯). Supports language codes: en-us, zh-cn, zh-tw,
// ja-jp, ko-kr, ru-ru, vi-vn, th-th, id-id, de-de, fr-fr, pt-pt, es-es.
//
// Note: the legacy hkrpg-launcher-static.hoyoverse.com endpoint still resolves but only
// returns social-media icons now — posts/banners moved to HYP.
const (
	HSRLauncherContentURL = "https://sg-hyp-api.hoyoverse.com/hyp/hyp-connect/api/getGameContent"
	HSRLauncherID         = "VYTpXlbWo8" // HoYoPlay global launcher
	HSRGameID             = "4ziysqXOQ8" // Honkai: Star Rail (global)
)

// WebHost scopes the account token to the website that issued it.
const WebHost = "launcher.march7th.cc"

// WebBaseURL is the Cyrene website (account system, news, device login).
const WebBaseURL = "https://" + WebHost

// AnnouncementUrl returns the website's server announcements as a JSON
// []NewsItem array (pinned first). Each entry becomes one card in the News
// page's "Server" tab. Empty string disables the tab.
const AnnouncementUrl = WebBaseURL + "/api/launcher/news"

// Project metadata for the About section
const ProjectName = "Cyrene Launcher"
const ProjectAuthor = "Firefly Shelter (original) · Cyrene (fork)"
const ProjectRepoUrl = "https://github.com/Mar7thDev/CyreneLauncher"

type ToolFile string

const (
	Tool7zaExe     ToolFile = "bin/7za.exe"
	Tool7zaDLL     ToolFile = "bin/7za.dll"
	Tool7zxaDLL    ToolFile = "bin/7zxa.dll"
	ToolHPatchzExe ToolFile = "bin/hpatchz.exe"
)

var RequiredFiles = map[ToolFile]string{
	Tool7zaExe:     "assets/7za.exe",
	Tool7zaDLL:     "assets/7za.dll",
	Tool7zxaDLL:    "assets/7zxa.dll",
	ToolHPatchzExe: "assets/hpatchz.exe",
}

func (t ToolFile) GetEmbedPath() string {
	return RequiredFiles[t]
}

func (t ToolFile) String() string {
	return string(t)
}
