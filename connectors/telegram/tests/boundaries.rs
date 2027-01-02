use openagentinbox_telegram::{decode, MAX_RESPONSE_BYTES};

const MAX_UPDATE_ID: u64 = 1 << 53;

fn page(updates: &[String]) -> String {
    format!(r#"{{"ok":true,"result":[{}]}}"#, updates.join(","))
}

fn update(id: u64) -> String {
    format!(r#"{{"update_id":{id}}}"#)
}

fn code(body: &str, limit: usize, offset: Option<u64>) -> Option<&'static str> {
    decode(200, body, limit, offset).code
}

#[test]
fn page_and_offset_boundaries() {
    let two = page(&[update(1), update(2)]);
    assert_eq!(code(&two, 2, None), None);
    assert_eq!(code(&two, 1, None), Some("invalid_updates"));
    assert_eq!(code(&two, 0, None), Some("invalid_request"));
    assert_eq!(code(&two, 101, None), Some("invalid_request"));
    assert_eq!(code(&two, 100, Some(1)), None);
    assert_eq!(code(&two, 100, Some(2)), Some("invalid_update_order"));
    assert_eq!(
        code(&page(&[update(2), update(2)]), 100, None),
        Some("invalid_update_order")
    );
    let last = page(&[update(MAX_UPDATE_ID)]);
    assert_eq!(code(&last, 1, Some(MAX_UPDATE_ID)), None);
    assert_eq!(
        code(&last, 1, Some(MAX_UPDATE_ID + 1)),
        Some("invalid_request")
    );
    assert_eq!(
        code(&page(&[update(MAX_UPDATE_ID + 1)]), 1, None),
        Some("invalid_updates")
    );
}

#[test]
fn an_oversized_body_is_uncertain_only_when_it_acknowledges() {
    let mut body = page(&[]);
    body.push_str(&" ".repeat(MAX_RESPONSE_BYTES - body.len()));
    assert_eq!(code(&body, 1, None), None);
    body.push(' ');
    for offset in [None, Some(1)] {
        let refused = decode(200, &body, 1, offset);
        assert_eq!(refused.code, Some("transport_unavailable"));
        assert_eq!(refused.outcome_unknown, offset.is_some());
    }
}

#[test]
fn decimals_are_not_integers() {
    for id in ["1.0", "1e0", "-1"] {
        let body = page(&[format!(r#"{{"update_id":{id}}}"#)]);
        assert_eq!(code(&body, 1, None), Some("invalid_updates"), "{id}");
    }
    for id in ["1.0", "1e0", "-1"] {
        let body = page(&[format!(
            r#"{{"update_id":1,"message":{{"message_id":{id},"date":0,"chat":{{"id":1,"type":"private"}}}}}}"#
        )]);
        let decoded = decode(200, &body, 1, None);
        let row = &decoded.rows.expect("page is kept")[0];
        assert_eq!(row.unsupported_reason, Some("invalid_message"), "{id}");
    }
}

#[test]
fn update_depth_stops_at_255_containers() {
    // The update object is one container. The arrays add the rest.
    let nested = |arrays: usize| {
        page(&[format!(
            r#"{{"update_id":1,"x":{}{}}}"#,
            "[".repeat(arrays),
            "]".repeat(arrays)
        )])
    };
    assert_eq!(code(&nested(254), 1, None), None);
    assert_eq!(code(&nested(255), 1, None), Some("invalid_updates"));
    assert_eq!(code(&nested(2000), 1, None), Some("invalid_response"));
}
