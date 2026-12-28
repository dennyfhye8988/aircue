//! airswipe-apple talks to Apple for airswipe: it logs in, and makes the certificate and profiles that sign the app.
//!
//!   airswipe-apple login DIR                         first line of stdin: {"email", "password"}
//!   airswipe-apple certificate DIR TEAM              makes the signing certificate, if there is none
//!   airswipe-apple certificate DIR TEAM key FILE     uses the certificate of this key (PKCS #8, DER)
//!   airswipe-apple certificate DIR TEAM new          makes another one. If Apple allows no more, it says
//!       {"event": "full", "certificates": [names]} and revokes the one in the answer {"revoke": name}
//!   airswipe-apple profile DIR TEAM BUNDLE UDID...   registers the phones and saves a new profile
//!
//! It answers with one JSON object per line on stdout; the last one is {"event":"done"} or {"event":"error"}.
//! DIR holds the session, the identity of the "Mac" that Apple trusts, and the signing key. The password is never
//! saved. Only a person's answer to "full" ever revokes a certificate.
use isideload::{
    anisette::{AnisetteDataGenerator, AnisetteProvider, remote_v3::{ANISETTE_STATE_KEY, RemoteV3AnisetteProvider}},
    auth::{
        apple_account::{AppToken, AppleAccount, TwoFactorCallbackParams, TwoFactorCallbackResponse},
        grandslam::GrandSlam,
    },
    dev::{app_ids::AppIdsApi, certificates::{CertificatesApi, DevelopmentCertificate}, developer_session::DeveloperSession, devices::DevicesApi, teams::{DeveloperTeam, TeamsApi}},
    sideload::{builder::MaxCertsBehavior, cert_identity::CertificateIdentity},
    util::{callbacks::MaxCertsCallbackBox, fs_storage::FsStorage, storage::SideloadingStorage},
};
use rootcause::prelude::*;
use rsa::{RsaPrivateKey, pkcs8::{DecodePrivateKey, EncodePrivateKey}};
use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use std::{fs, io::{BufRead, Write}, os::unix::fs::{OpenOptionsExt, PermissionsExt}, path::{Path, PathBuf}, sync::Arc, time::{SystemTime, UNIX_EPOCH}};
use tokio::sync::RwLock;
use x509_cert::{Certificate, der::Decode};

const MACHINE: &str = "airswipe";
/// The .p12 needs a password; the file's mode protects it.
const P12_PASSWORD: &str = "airswipe";
/// Where the library keeps the private key: the SHA-256 of the name we give it, MACHINE.
const KEY_FILE: &str = "a543f4c4d45ee1550de8dd266b61b0a3209d9eaf760ec014eb570ee484e9b960/key";

#[derive(Serialize, Deserialize)]
struct Session { adsid: String, token: String, duration: u64, expiry: u64 }

/// An error that airswipe handles by its code.
#[derive(Debug)]
struct Coded(&'static str, String);
type Fail = Coded;
impl From<Report> for Coded { fn from(e: Report) -> Self { Coded("apple", first_line(&e)) } }
impl From<std::io::Error> for Coded { fn from(e: std::io::Error) -> Self { Coded("error", e.to_string()) } }
impl From<serde_json::Error> for Coded { fn from(e: serde_json::Error) -> Self { Coded("error", e.to_string()) } }

/// The messages of a report, without its decoration.
fn first_line(e: &Report) -> String {
    let text = e.to_string();
    let lines: Vec<&str> = text.lines().map(|l| l.trim_matches(|c: char| !c.is_alphanumeric() && !"()'\"".contains(c))).filter(|l| !l.is_empty() && !l.contains(".rs:")).collect();
    lines.into_iter().take(3).collect::<Vec<_>>().join(": ")
}

fn say(v: Value) {
    let mut out = std::io::stdout().lock();
    let _ = writeln!(out, "{v}");
    let _ = out.flush();
}

fn read_line() -> Option<Value> {
    let mut s = String::new();
    if std::io::stdin().lock().read_line(&mut s).ok()? == 0 { return None; }
    serde_json::from_str(&s).ok()
}

/// Replaces a file in one step. Only this user can read it.
fn save(path: &Path, data: &[u8]) -> std::io::Result<()> {
    let new = path.with_extension("new");
    let _ = fs::remove_file(&new);
    let mut f = fs::OpenOptions::new().write(true).create_new(true).mode(0o600).open(&new)?;
    f.write_all(data)?;
    f.sync_all()?;
    fs::rename(new, path)
}

/// The "Mac" that the saved session belongs to, which computers that sync get too. The library names its file
/// ANISETTE_STATE_KEY, and changes that when Apple may refuse older ones. So a login uses the library's file, and
/// becomes the session's "Mac" once it has worked. Sessions from before such a change keep theirs.
const SESSION_MAC: &str = "ani_state";
struct SessionMac(FsStorage);
impl SideloadingStorage for SessionMac {
    fn store(&self, _: &str, value: &str) -> Result<(), Report> { self.0.store(SESSION_MAC, value) }
    fn retrieve(&self, _: &str) -> Result<Option<String>, Report> { self.0.retrieve(SESSION_MAC) }
    fn delete(&self, _: &str) -> Result<bool, Report> { self.0.delete(SESSION_MAC) }
    fn store_data(&self, _: &str, value: &[u8]) -> Result<(), Report> { self.0.store_data(SESSION_MAC, value) }
    fn retrieve_data(&self, _: &str) -> Result<Option<Vec<u8>>, Report> { self.0.retrieve_data(SESSION_MAC) }
}

fn anisette(storage: Box<dyn SideloadingStorage>) -> Result<RemoteV3AnisetteProvider, Report> {
    let p = RemoteV3AnisetteProvider::default_provider()?.set_storage(storage);
    Ok(match std::env::var("AIRSWIPE_ANISETTE_URL") { Ok(url) if !url.is_empty() => p.set_url(&url), _ => p })
}

async fn login(dir: &Path) -> Result<Value, Fail> {
    let first = read_line().ok_or(Coded("usage", "no email and password".into()))?;
    let field = |k: &str| first[k].as_str().filter(|s| !s.is_empty()).map(str::to_string).ok_or(Coded("usage", format!("no {k}")));
    let (email, password) = (field("email")?.trim().to_lowercase(), field("password")?);
    let ask = |p: TwoFactorCallbackParams| async move {
        let numbers: Vec<Value> = p.numbers.iter().map(|n| json!({"id": n.id, "ends": n.last_two_digits})).collect();
        // Apple doesn't always say how it sends the code. Then there may be no trusted device.
        if p.unknown {
            return Ok(match p.numbers.first() { Some(n) => TwoFactorCallbackResponse::SendSms(n.id), None => TwoFactorCallbackResponse::SendToDevices });
        }
        say(json!({"event": "code", "sms": p.sms, "numbers": numbers, "problem": p.last_error.map(|e| e.to_string())}));
        let Some(a) = tokio::task::spawn_blocking(read_line).await? else { return Ok(TwoFactorCallbackResponse::Abort) };
        if let Some(id) = a["sms"].as_u64() { return Ok(TwoFactorCallbackResponse::SendSms(id.try_into()?)); }
        if a["devices"] == true { return Ok(TwoFactorCallbackResponse::SendToDevices); }
        Ok(match a["code"].as_str() { Some(c) => TwoFactorCallbackResponse::SubmitCode(c.trim().to_string()), None => TwoFactorCallbackResponse::Abort })
    };
    let mut account = AppleAccount::builder(&email).anisette_provider(anisette(Box::new(FsStorage::new(dir.to_path_buf())))?).err_429_retries(Some(2)).login(&password, ask).await.map_err(|e| {
        let e = Coded("login", first_line(&e.into()));
        if e.1.contains("-29004") { let _ = fs::remove_file(dir.join(ANISETTE_STATE_KEY)); } // Apple refuses this "Mac": the next try gets another
        e
    })?;
    let t = account.get_app_token("xcode.auth").await.map_err(|e| Coded("login", first_line(&e.into())))?;
    let adsid = account.spd.as_ref().and_then(|d| d.get("adsid")).and_then(|v| v.as_string()).ok_or(Coded("login", "Apple's answer has no account ID".into()))?.to_string();
    let s = Session { adsid, token: t.token, duration: t.duration, expiry: t.expiry };
    // Before it is saved, so that a session that can't be used doesn't replace one that can.
    let teams = open(anisette(Box::new(FsStorage::new(dir.to_path_buf())))?, &s).await?.list_teams().await?;
    save(&dir.join(SESSION_MAC), &fs::read(dir.join(ANISETTE_STATE_KEY))?)?;
    save(&dir.join("session.json"), &serde_json::to_vec(&s)?)?;
    Ok(json!({"teams": teams.iter().map(|t| json!({"id": t.team_id, "name": t.name, "type": t.r#type, "status": t.status})).collect::<Vec<_>>()}))
}

fn seconds(expiry: u64) -> u64 { if expiry > 100_000_000_000 { expiry / 1000 } else { expiry } }

async fn open(p: RemoteV3AnisetteProvider, s: &Session) -> Result<DeveloperSession, Fail> {
    let client = Arc::new(GrandSlam::new(p.get_client_info().await?, false, None).await?);
    let token = AppToken { token: s.token.clone(), duration: s.duration, expiry: s.expiry };
    Ok(DeveloperSession::new(token, s.adsid.clone(), client, AnisetteDataGenerator::new(Arc::new(RwLock::new(p)))))
}

/// The saved session, and the team in it.
async fn resume(dir: &Path, team: &str) -> Result<(DeveloperSession, DeveloperTeam), Fail> {
    let raw = fs::read(dir.join("session.json")).map_err(|_| Coded("session", "not logged in to Apple".into()))?;
    let s: Session = serde_json::from_slice(&raw)?;
    if seconds(s.expiry) <= SystemTime::now().duration_since(UNIX_EPOCH).unwrap_or_default().as_secs() {
        return Err(Coded("session", "the login to Apple has expired".into()));
    }
    let mut dev = open(anisette(Box::new(SessionMac(FsStorage::new(dir.to_path_buf()))))?, &s).await?;
    let team = dev.list_teams().await?.into_iter().find(|t| t.team_id == team).ok_or(Coded("session", format!("the Apple account has no team {team}")))?;
    Ok((dev, team))
}

/// Whether a certificate is for this RSA key: both hold the same 2048-bit modulus.
fn belongs(certificate: &[u8], key: &[u8]) -> bool {
    let start = [0x02, 0x82, 0x01, 0x01, 0x00]; // a DER integer of 257 bytes
    certificate.windows(start.len()).position(|w| w == start)
        .and_then(|i| certificate.get(i + start.len()..i + start.len() + 256))
        .is_some_and(|modulus| key.windows(256).any(|w| w == modulus))
}

/// What a person knows a certificate by. The end of the serial number tells equal names apart.
fn label(c: &DevelopmentCertificate, all: &[DevelopmentCertificate]) -> String {
    let name = |c: &DevelopmentCertificate| c.machine_name.clone().filter(|n| !n.is_empty()).or(c.name.clone()).unwrap_or("unnamed".into());
    let serial = c.serial_number.clone().unwrap_or_default();
    if all.iter().filter(|o| name(o) == name(c)).count() > 1 { format!("{} {}", name(c), &serial[serial.len().saturating_sub(6)..]) } else { name(c) }
}

/// Which key signs: the one that is here, one that the user brings, or a new one.
enum Key { Ours, Theirs(Vec<u8>), New }

async fn certificate(dir: &Path, team: &str, key: Key) -> Result<Value, Fail> {
    let (mut dev, team) = resume(dir, team).await?;
    // The library makes a new certificate whenever it doesn't find its own, also if only the look-up failed.
    // So look here first: a free account can have one, and making another can end the one in use.
    let certs = dev.list_ios_certs(&team).await?;
    let names = || certs.iter().map(|c| label(c, &certs)).collect::<Vec<_>>().join(", ");
    let id = match key {
        Key::New => {
            // A key that is still here is from a try that failed. Apple may have made its certificate.
            let fresh = dir.join("new-key");
            let full = MaxCertsBehavior::Prompt(Box::new(ask_which) as MaxCertsCallbackBox);
            let id = CertificateIdentity::retrieve(MACHINE, MACHINE, &mut dev, &team, &FsStorage::new(fresh), &full).await;
            id?
        }
        Key::Ours | Key::Theirs(_) => {
            let theirs = matches!(key, Key::Theirs(_));
            let raw = match key { Key::Theirs(raw) => raw, _ => fs::read(dir.join(KEY_FILE)).unwrap_or_default() };
            let now = SystemTime::now().duration_since(UNIX_EPOCH).unwrap_or_default();
            let ours = certs.iter().filter_map(|c| c.cert_content.as_ref()).filter(|d| belongs(d.as_ref(), &raw))
                .filter_map(|d| Certificate::from_der(d.as_ref()).ok()).find(|c| c.tbs_certificate.validity.not_after.to_unix_duration() > now);
            match ours {
                Some(certificate) => CertificateIdentity {
                    machine_id: String::new(), machine_name: MACHINE.into(), certificate,
                    private_key: RsaPrivateKey::from_pkcs8_der(&raw).map_err(|e| Coded("key", format!("the key is unreadable: {e}")))?,
                },
                None if theirs => return Err(Coded("key", format!("the Apple account has no valid certificate for this key; it has {}", if certs.is_empty() { "none".into() } else { names() }))),
                None if !certs.is_empty() => return Err(Coded("certificate", format!("the Apple account already has a certificate whose key isn't on this computer: {}", names()))),
                // The name only decides which file has the key.
                None => CertificateIdentity::retrieve(MACHINE, MACHINE, &mut dev, &team, &FsStorage::new(dir.to_path_buf()), &MaxCertsBehavior::<MaxCertsCallbackBox>::Error).await?,
            }
        }
    };
    let file = dir.join(KEY_FILE);
    fs::create_dir_all(file.parent().unwrap_or(dir))?;
    let raw = id.private_key.to_pkcs8_der().map_err(|e| Coded("key", e.to_string()))?;
    let identity = dir.join("identity.p12");
    // The key that was used until now may be the only copy.
    if fs::read(&file).is_ok_and(|old| old != raw.as_bytes()) && let Ok(old) = fs::read(&identity) {
        save(&dir.join("previous.p12"), &old)?;
    }
    save(&file, raw.as_bytes())?;
    save(&identity, &id.as_p12(P12_PASSWORD).await?)?;
    let _ = fs::remove_dir_all(dir.join("new-key"));
    Ok(json!({}))
}

/// The account has as many certificates as Apple allows. Only a person may choose one to revoke.
fn ask_which(certs: Vec<DevelopmentCertificate>) -> std::pin::Pin<Box<dyn Future<Output = Result<Option<Vec<String>>, Report>> + Send>> {
    Box::pin(async move {
        let names: Vec<String> = certs.iter().map(|c| label(c, &certs)).collect();
        say(json!({"event": "full", "certificates": names}));
        let answer = tokio::task::spawn_blocking(read_line).await?;
        let chosen = answer.and_then(|a| a["revoke"].as_str().map(str::to_string));
        Ok(certs.iter().zip(&names).find(|(_, n)| Some(*n) == chosen.as_ref()).and_then(|(c, _)| c.serial_number.clone()).map(|s| vec![s]))
    })
}

async fn profile(dir: &Path, team: &str, bundle: &str, udids: &[String]) -> Result<Value, Fail> {
    let (mut dev, team) = resume(dir, team).await?;
    for u in udids { dev.ensure_device_registered(&team, "iPhone", u, None).await?; }
    let ids = dev.list_app_ids(&team, None).await?;
    let app = match ids.app_ids.into_iter().find(|a| a.identifier == bundle) {
        Some(a) => a,
        None => dev.add_app_id(&team, "airswipe", bundle, None).await?,
    };
    let p = dev.download_team_provisioning_profile(&team, &app, None).await?;
    save(&dir.join("app.mobileprovision"), p.encoded_profile.as_ref())?;
    Ok(json!({"uuid": p.uuid}))
}

#[tokio::main]
async fn main() {
    unsafe { libc::umask(0o077) }; // the library writes the key itself
    #[allow(deprecated)] // the library uses it too
    let _ = rustls::crypto::ring::default_provider().install_default();
    let _ = isideload::init();
    let a: Vec<String> = std::env::args().skip(1).collect();
    let words: Vec<&str> = a.iter().map(String::as_str).collect();
    let result = match words.as_slice() {
        [command, dir, rest @ ..] => {
            let dir = PathBuf::from(dir);
            let ready = fs::create_dir_all(&dir).and_then(|_| fs::set_permissions(&dir, fs::Permissions::from_mode(0o700)));
            match (ready, *command, rest) {
                (Err(e), ..) => Err(e.into()),
                (_, "login", []) => login(&dir).await,
                (_, "certificate", [team]) => certificate(&dir, team, Key::Ours).await,
                (_, "certificate", [team, "new"]) => certificate(&dir, team, Key::New).await,
                (_, "certificate", [team, "key", file]) => match fs::read(file) { Ok(raw) => certificate(&dir, team, Key::Theirs(raw)).await, Err(e) => Err(e.into()) },
                (_, "profile", [team, bundle, _, ..]) => profile(&dir, team, bundle, &a[4..]).await,
                _ => Err(Coded("usage", "see the top of apple/src/main.rs".into())),
            }
        }
        _ => Err(Coded("usage", "see the top of apple/src/main.rs".into())),
    };
    let code = match result {
        Ok(mut v) => { v["event"] = "done".into(); say(v); 0 }
        Err(Coded(code, message)) => { say(json!({"event": "error", "code": code, "message": message})); 1 }
    };
    // Not a return: a read of stdin may still wait.
    std::process::exit(code);
}
