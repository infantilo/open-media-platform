//! `/ui/manifest.json` + `/ui/bundle.js` — gleiches `include_str!`-Muster wie `omp-ptz`.

use omp_node_sdk::RawResponse;

const MANIFEST: &str = include_str!("../ui/manifest.json");
const BUNDLE: &str = include_str!("../ui/bundle.js");
const REPLAY_MANIFEST: &str = include_str!("../ui/replay-manifest.json");
const REPLAY_BUNDLE: &str = include_str!("../ui/replay.js");

pub fn route(method: &str, path: &str, replay: bool) -> Option<RawResponse> {
    if method != "GET" {
        return None;
    }
    let path = path.split('?').next().unwrap_or(path);
    let (manifest, bundle) = if replay { (REPLAY_MANIFEST, REPLAY_BUNDLE) } else { (MANIFEST, BUNDLE) };
    match path {
        "/ui/manifest.json" => Some(RawResponse { status: 200, content_type: "application/json", body: manifest.as_bytes().to_vec() }),
        "/ui/bundle.js" => Some(RawResponse { status: 200, content_type: "text/javascript", body: bundle.as_bytes().to_vec() }),
        _ => None,
    }
}
