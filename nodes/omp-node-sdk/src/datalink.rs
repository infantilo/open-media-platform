//! Steuerdaten-Leitung zwischen zwei Nodes (z. B. PTZ-Steuerung → Kamera): im Flow-Editor verbunden wie jedes Signal
//! (IS-04-Sender/-Receiver, Format „data“), übertragen über den Plattform-Bus. Der Kanal ist die ID des Senders; die
//! Gegenseiten sprechen ihr gewohntes UDP-Protokoll mit einer Brücke auf dem eigenen Rechner, die Datagramme unverändert
//! weiterreicht — damit funktioniert die Leitung auch zwischen Rechnern und ohne Adressen.

use std::net::SocketAddr;

use futures_util::StreamExt;
use tokio::net::UdpSocket;
use tokio::task::JoinHandle;

use crate::health::{NatsTlsConfig, connect_client};

/// Transport und Medientyp der Sender/Receiver einer Steuerdaten-Leitung.
pub const TRANSPORT_BUS: &str = "urn:x-omp:transport:bus";
pub const MEDIA_TYPE_PTZ: &str = "application/vnd.omp.ptz";

/// Läuft, bis das Objekt fallengelassen wird.
pub struct Bridge(JoinHandle<()>);

impl Drop for Bridge {
    fn drop(&mut self) {
        self.0.abort();
    }
}

fn subject(sender_id: &str, direction: &str) -> String {
    format!("omp.link.{sender_id}.{direction}")
}

/// Seite des Senders (Steuerung): liefert die lokale Adresse, an die das Protokoll gesendet wird.
pub async fn controller(nats_url: &str, sender_id: &str) -> std::io::Result<(SocketAddr, Bridge)> {
    let sock = UdpSocket::bind("127.0.0.1:0").await?;
    let address = sock.local_addr()?;
    let client = connect_client(nats_url, &NatsTlsConfig::from_env(), "omp-datalink").await.map_err(std::io::Error::other)?;
    let mut replies = client.subscribe(subject(sender_id, "up")).await.map_err(std::io::Error::other)?;
    let down = subject(sender_id, "down");
    let task = tokio::spawn(async move {
        let mut buf = [0u8; 1500];
        let mut peer: Option<SocketAddr> = None;
        loop {
            tokio::select! {
                got = sock.recv_from(&mut buf) => if let Ok((n, from)) = got {
                    peer = Some(from);
                    let _ = client.publish(down.clone(), buf[..n].to_vec().into()).await;
                },
                got = replies.next() => match (got, peer) {
                    (Some(m), Some(to)) => drop(sock.send_to(&m.payload, to).await),
                    (Some(_), None) => {}
                    (None, _) => break,
                },
            }
        }
    });
    Ok((address, Bridge(task)))
}

/// Seite des Receivers (Gerät): reicht die Datagramme des Senders an `target` weiter und die Antworten zurück.
pub async fn device(nats_url: &str, sender_id: &str, target: SocketAddr) -> std::io::Result<Bridge> {
    let sock = UdpSocket::bind(if target.is_ipv6() { "[::]:0" } else { "0.0.0.0:0" }).await?;
    sock.connect(target).await?;
    let client = connect_client(nats_url, &NatsTlsConfig::from_env(), "omp-datalink").await.map_err(std::io::Error::other)?;
    let mut commands = client.subscribe(subject(sender_id, "down")).await.map_err(std::io::Error::other)?;
    let up = subject(sender_id, "up");
    Ok(Bridge(tokio::spawn(async move {
        let mut buf = [0u8; 1500];
        loop {
            tokio::select! {
                got = sock.recv(&mut buf) => if let Ok(n) = got {
                    let _ = client.publish(up.clone(), buf[..n].to_vec().into()).await;
                },
                got = commands.next() => match got {
                    Some(m) => drop(sock.send(&m.payload).await),
                    None => break,
                },
            }
        }
    })))
}
