use std::process::Command;

use tauri::{AppHandle, Url};
use tauri_plugin_updater::UpdaterExt;

/// Downloads the newest app through the user's own panel, installs it and
/// restarts. The plugin refuses files not signed with our key.
#[tauri::command]
pub async fn update_app(app: AppHandle, server: Url, token: String) -> Result<(), String> {
    let file = |name: &str| server.join(&format!("/api/app/{name}")).map_err(|e| e.to_string());
    let pacman = installed_by_pacman();
    let mut builder = app
        .updater_builder()
        .endpoints(vec![file("latest.json")?])
        .and_then(|b| b.header("Authorization", format!("Bearer {token}")))
        .map_err(|e| e.to_string())?;
    if pacman {
        builder = builder.target("linux-x86_64-pacman");
    }
    let mut update = builder
        .build()
        .map_err(|e| e.to_string())?
        .check()
        .await
        .map_err(|e| format!("Nie udało się sprawdzić aktualizacji: {e}"))?
        .ok_or("Masz już najnowszą wersję aplikacji.")?;

    // The manifest names GitHub addresses; fetch the same file through the panel.
    let name = update.download_url.path_segments().and_then(|mut s| s.next_back()).unwrap_or_default().to_owned();
    update.download_url = file(&name)?;
    let bytes = update
        .download(|_, _| {}, || {})
        .await
        .map_err(|e| format!("Nie udało się pobrać aktualizacji: {e}"))?;

    // Installing may wait for the user to type a password.
    tauri::async_runtime::spawn_blocking(move || {
        if pacman { install_with_pacman(&bytes) } else { update.install(bytes).map_err(|e| e.to_string()) }
    })
    .await
    .map_err(|e| e.to_string())?
    .map_err(|e| format!("Nie udało się zainstalować aktualizacji: {e}"))?;
    app.restart()
}

/// The CachyOS and Arch package holds the same program as the .deb one, so the
/// plugin would try to use dpkg.
fn installed_by_pacman() -> bool {
    cfg!(target_os = "linux")
        && std::env::var_os("APPIMAGE").is_none()
        && std::env::current_exe().is_ok_and(|exe| {
            Command::new("pacman").arg("-Qqo").arg(exe).output().is_ok_and(|out| out.status.success())
        })
}

fn install_with_pacman(package: &[u8]) -> Result<(), String> {
    let dir = tempfile::tempdir().map_err(|e| e.to_string())?; // readable only by this user
    let path = dir.path().join("panel-vps.pkg.tar.zst");
    std::fs::write(&path, package).map_err(|e| e.to_string())?;
    let out = Command::new("pkexec")
        .args(["pacman", "-U", "--noconfirm"])
        .arg(&path)
        .output()
        .map_err(|e| format!("pkexec: {e}"))?;
    if out.status.success() {
        return Ok(());
    }
    Err(String::from_utf8_lossy(&out.stderr).trim().to_owned())
}
