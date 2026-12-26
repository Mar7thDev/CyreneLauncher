import useLauncherStore from '@/stores/launcherStore';
import useSettingStore, { type HoneyServerChannel } from '@/stores/settingStore';
import { FSService } from '@bindings/cyrene-launcher/internal/fs-service';
import { GitService } from '@bindings/cyrene-launcher/internal/git-service';
import i18n from 'i18next';
import { toast } from 'react-toastify';

// Each local channel's March7thHoney server is downloaded from GitHub releases
// into its own folder (test: ordinary releases, prod: prod-* prereleases).
const HONEY_SERVER_SOURCES: Record<HoneyServerChannel, string> = {
    test: "honey_test",
    prod: "honey_prod",
}

export const HONEY_TEST_SERVER_ROOT = "./server"
export const HONEY_PROD_SERVER_ROOT = "./server_prod"

export function honeyServerRoot(channel: HoneyServerChannel): string {
    return channel === "test" ? HONEY_TEST_SERVER_ROOT : HONEY_PROD_SERVER_ROOT
}

export function honeyServerExe(channel: HoneyServerChannel): string {
    return `${honeyServerRoot(channel)}/March7thHoney.exe`
}

function deployError(error: string): string {
    return error === "server_running" ? i18n.t("home.toast_local_server_running") : error
}

// Resolves the newest version. A failed check is reported here and returns an empty version.
export async function CheckUpdateHoneyServer(
    channel: HoneyServerChannel,
    honeyServerVersion: string
): Promise<{ isUpdate: boolean; isExists: boolean; version: string }> {
    const isExists = await FSService.FileExists(honeyServerExe(channel))
    let ok = false
    let latestVersion = ""
    let error = ""
    try {
        ;[ok, latestVersion, error] = await GitService.GetLatestServerVersion(HONEY_SERVER_SOURCES[channel])
    } catch (err: any) {
        error = String(err)
    }

    if (!ok) {
        toast.error(i18n.t("home.toast_honey_check_failed", { error }))
        return { isUpdate: false, isExists, version: "" }
    }

    const isUpdate = isExists && latestVersion !== honeyServerVersion
    return { isUpdate, isExists, version: latestVersion }
}

export async function UpdateHoneyServer(serverVersion: string, channel: HoneyServerChannel): Promise<boolean> {
    const { setDownloadType } = useLauncherStore.getState()
    const { setHoneyTestServerVersion, setHoneyProdServerVersion } = useSettingStore.getState()

    setDownloadType("Downloading local server...")
    const [ok, error] = await GitService.DownloadServerProgress(HONEY_SERVER_SOURCES[channel], serverVersion)
    if (!ok) {
        toast.error(deployError(error))
        setDownloadType("Download local server failed")
        return false
    }

    setDownloadType("Deploying local server...")
    const [unzipped, unzipError] = await GitService.UnzipServer()
    if (!unzipped) {
        toast.error(deployError(unzipError))
        setDownloadType("Deploy local server failed")
        return false
    }
    const deployed = await FSService.FileExists(honeyServerExe(channel))
    if (!deployed) {
        toast.error("Local server was downloaded, but March7thHoney.exe was not found after deployment.")
        setDownloadType("Deploy local server failed")
        return false
    }

    if (channel === "test") setHoneyTestServerVersion(serverVersion)
    else setHoneyProdServerVersion(serverVersion)
    setDownloadType("Download local server successfully")
    return true
}
