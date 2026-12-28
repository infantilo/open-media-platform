//! Verbindung des Ton-Eingangs (IS-05) mit der Engine.

use std::sync::{Arc, Mutex};

use omp_node_sdk::connection::{ReceiverControl, ReceiverResource};
use omp_node_sdk::is04::RegistryClient;

use crate::supervisor::Engine;

pub struct InputControl {
    pub registry: RegistryClient,
    pub engine: Engine,
    pub flow: Arc<Mutex<Option<String>>>,
}

impl ReceiverControl for InputControl {
    fn apply(&self, resource: &ReceiverResource) {
        let flow = match (&resource.sender_id, resource.master_enable) {
            (Some(id), true) => match self.registry.get_sender(id).map(|s| s.flow_id) {
                Ok(Some(f)) => Some(f),
                Ok(None) => return eprintln!("omp-plugin-host: Sender {id} hat keine flow_id"),
                Err(e) => return eprintln!("omp-plugin-host: Sender {id}: {e}"),
            },
            _ => None,
        };
        *self.flow.lock().expect("lock poisoned") = flow.clone();
        connect(&self.engine, flow);
    }
}

pub fn connect(engine: &Engine, flow: Option<String>) {
    let engine = engine.lock().expect("lock poisoned").clone();
    if let Some(e) = engine
        && let Err(err) = e.connect_input(0, flow)
    {
        eprintln!("omp-plugin-host: {err}");
    }
}

