part of 'gateway.dart';

const noticeTypes = [
  'GENERAL',
  'RENT_REMINDER',
  'ARREARS',
  'RENT_REVIEW',
  'RENEWAL',
  'TERMINATION',
  'ENTRY',
  'BREACH',
];

class TenancyNotice {
  TenancyNotice(Map<String, dynamic> o, String tenancy)
    : id = _id(o, 'id'),
      kind = _text(o, 'notice_type'),
      summary = _text(o, 'summary'),
      status = _text(o, 'status'),
      issuer = _text(o, 'issued_by'),
      channel = _text(o, 'delivery_channel'),
      requested = _optional(o, 'requested_effective_date'),
      effective = _optional(o, 'effective_date'),
      issued = _optional(o, 'issued_at'),
      delivered = _optional(o, 'delivered_at'),
      ack = _optional(o, 'acknowledged_at'),
      dispute = _optional(o, 'dispute_reason'),
      failure = _optional(o, 'failure_reason'),
      ref = _optional(o, 'delivery_ref'),
      document = _optional(o, 'document_media_id') {
    if (_id(o, 'tenancy_id') != tenancy ||
        !noticeTypes.contains(kind) ||
        !['TENANT', 'OWNER'].contains(issuer)) {
      throw Problem.contract;
    }
  }
  final String id,
      kind,
      summary,
      status,
      issuer,
      channel,
      requested,
      effective,
      issued,
      delivered,
      ack,
      dispute,
      failure,
      ref,
      document;
  bool permits(LeaseTask task) => switch (task) {
    LeaseTask.issueNotice =>
      issuer == 'OWNER' && ['DRAFT', 'DELIVERY_FAILED'].contains(status),
    LeaseTask.delivery =>
      issuer == 'OWNER' && status == 'ISSUED' && channel != 'PLATFORM',
    LeaseTask.acknowledge => issuer == 'TENANT' && status == 'DELIVERED',
    _ => false,
  };
}

class NoticeTemplate {
  NoticeTemplate(Map<String, dynamic> o, String country, String kind)
    : id = _id(o, 'id'),
      title = _text(o, 'title'),
      version = _revision(o, 'version_no'),
      days = _integer(o, 'min_notice_days') {
    if (o['country'] != country ||
        o['notice_type'] != kind ||
        o['status'] != 'ACTIVE') {
      throw Problem.contract;
    }
  }
  final String id, title;
  final int days, version;
}

extension NoticeTemplates on Gateway {
  Future<List<NoticeTemplate>> noticeTemplates(
    Session s,
    String country,
    String kind,
  ) async {
    if (!RegExp(r'^[A-Z]{2}$').hasMatch(country) ||
        !noticeTypes.contains(kind)) {
      throw Problem.invalid;
    }
    final data = await _request(
      '/api/v1/owner/notice-templates',
      method: 'GET',
      bearer: await _ownerBearer(s),
      filters: {'country': country, 'notice_type': kind},
      paginated: true,
    );
    return _leaseList(
      data['data'],
    ).map((v) => NoticeTemplate(v, country, kind)).toList();
  }
}
