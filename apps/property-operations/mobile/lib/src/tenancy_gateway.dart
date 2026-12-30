part of 'gateway.dart';

enum LeaseTask {
  draftNotice,
  issueNotice,
  delivery,
  acknowledge,
  settle,
  concede,
  moveIn,
  cancel,
  issue,
  returnItem,
  arrivalItem,
  arrivalSubmit,
  departureItem,
  departureSubmit,
  renew,
  respond,
  moveOut,
}

enum LeasePanel {
  policy,
  notices,
  deposit,
  access,
  arrival,
  renewals,
  moveOut,
  departure,
}

class AccessRecord {
  AccessRecord(Map<String, dynamic> o)
    : id = _id(o, 'id'),
      type = _text(o, 'item_type'),
      label = _text(o, 'label'),
      count = _revision(o, 'quantity'),
      issued = _text(o, 'issued_at'),
      returned = o['returned_at'] == null
          ? null
          : _integer(o, 'returned_quantity'),
      notes = _optional(o, 'notes');
  final String id, type, label, issued, notes;
  final int count;
  final int? returned;
}

class InspectionRecord {
  InspectionRecord(Map<String, dynamic> o, String tenancy, bool outgoing)
    : status = _text(o, 'status'),
      items = _leaseList(o['items'])
          .map(
            (v) => (
              id: _id(v, 'id'),
              room: _text(v, 'room'),
              item: _text(v, 'item'),
              condition: _text(v, 'condition'),
              notes: _optional(v, 'notes'),
              party: _text(v, 'recorded_by_party'),
              evidence: v['media_ids'] == null
                  ? 0
                  : (v['media_ids'] as List).length,
              correction: v['supersedes_id'] != null,
              addendum: v['addendum'] == true,
            ),
          )
          .toList() {
    if (_id(o, 'tenancy_id') != tenancy ||
        o['phase'] != (outgoing ? 'MOVE_OUT' : 'MOVE_IN')) {
      throw Problem.contract;
    }
  }
  final String status;
  final List<
    ({
      String id,
      String room,
      String item,
      String condition,
      String notes,
      String party,
      int evidence,
      bool correction,
      bool addendum,
    })
  >
  items;
}

class RenewalRecord {
  RenewalRecord(Map<String, dynamic> o, String tenancy)
    : id = _id(o, 'id'),
      status = _text(o, 'status'),
      deadline = _text(o, 'respond_by'),
      addendum = _optional(o, 'addendum_agreement_id'),
      rounds = _leaseList(o['rounds'])
          .map(
            (v) => (
              number: _revision(v, 'round_no'),
              months: _revision(v, 'term_months'),
              rent: _revision(v, 'rent_minor'),
              currency: _currency(v),
              start: _day(v, 'start_date'),
              party: _text(v, 'proposed_by'),
              reason: _optional(v, 'change_explanation'),
            ),
          )
          .toList() {
    if (_id(o, 'tenancy_id') != tenancy) throw Problem.contract;
  }
  final String id, status, deadline, addendum;
  final List<
    ({
      int number,
      int months,
      int rent,
      String currency,
      String start,
      String party,
      String reason,
    })
  >
  rounds;
}

class MoveOutRecord {
  MoveOutRecord(Map<String, dynamic> o, String tenancy)
    : status = _text(o, 'status'),
      date = _day(o, 'move_out_date'),
      appointment = _optional(o, 'inspection_at'),
      inspected = _optional(o, 'inspected_at'),
      returned = _optional(o, 'keys_returned_at'),
      completed = _optional(o, 'completed_at'),
      market = o['return_to_market'] == true {
    if (_id(o, 'tenancy_id') != tenancy) throw Problem.contract;
  }
  final String status, date, appointment, inspected, returned, completed;
  final bool market;
}

class RentLedger {
  RentLedger(Map<String, dynamic> o, OwnerTenancy lease, RentDue due)
    : row = RentDue(o, lease.id),
      start = _day(o, 'period_start'),
      end = _day(o, 'period_end'),
      payment = _optional(o, 'last_payment_status'),
      reference = _optional(o, 'payment_intent_ref'),
      reason = _optional(o, 'status_reason'),
      events = _leaseList(o['history'] ?? [])
          .map(
            (v) => (
              status: _text(v, 'to_status'),
              source: _text(v, 'source'),
              date: _text(v, 'occurred_at'),
              reason: _optional(v, 'reason'),
              ref: _optional(v, 'payment_ref'),
              paid: v['paid_minor'] == null ? null : _integer(v, 'paid_minor'),
            ),
          )
          .toList() {
    if (row.id != due.id || row.currency != lease.currency) {
      throw Problem.contract;
    }
  }
  final RentDue row;
  final String start, end, payment, reference, reason;
  final List<
    ({
      String status,
      String source,
      String date,
      String reason,
      String ref,
      int? paid,
    })
  >
  events;
  List<String> get choices => [
    if (['DUE', 'PARTIAL', 'OVERDUE', 'PAID'].contains(row.status)) 'DISPUTE',
    if (row.status == 'DISPUTED') 'REINSTATE',
    if (row.paid == 0 &&
        ['SCHEDULED', 'DUE', 'OVERDUE', 'DISPUTED'].contains(row.status))
      'WAIVE',
  ];
}

class PropertyPolicy {
  PropertyPolicy(Map<String, dynamic> o)
    : country = _text(o, 'country'),
      region = _optional(o, 'region'),
      version = _integer(o, 'version_no') {
    final r = _object(o['rules']);
    if (o['approved'] is! bool ||
        r['automatic_late_fees'] is! bool ||
        r['deposit_silence_acceptance'] is! bool) {
      throw Problem.contract;
    }
    approved = o['approved'];
    automatic = r['automatic_late_fees'];
    accepts = r['deposit_silence_acceptance'];
    bps = _integer(r, 'max_late_fee_bps');
    response = _revision(r, 'deposit_response_days');
    release = _revision(r, 'deposit_release_days_max');
    if (bps < 0 ||
        bps > 5000 ||
        version < 0 ||
        (approved ? version == 0 : automatic || accepts)) {
      throw Problem.contract;
    }
  }
  final String country, region;
  final int version;
  late final bool approved, automatic, accepts;
  late final int bps, response, release;
}

class RentFeeReview {
  RentFeeReview(this.lease, this.entry, this.policy, LeaseAgreement a) {
    final v = a.revision;
    final row = entry.row;
    if (v == null ||
        a.id != lease.agreement ||
        a.status != 'EFFECTIVE' ||
        a.propertyId != lease.propertyId ||
        (a.tenancy.isNotEmpty && a.tenancy != lease.id) ||
        row.tenancy != lease.id ||
        row.currency != lease.currency ||
        row.kind != 'RENT' ||
        row.status != 'OVERDUE' ||
        _currency(v.terms) != lease.currency ||
        lease.rent <= 0) {
      throw Problem.contract;
    }
    version = v.number;
    amount = v.terms['late_fee_minor'] == null
        ? 0
        : _integer(v.terms, 'late_fee_minor');
    if (amount < 0) throw Problem.contract;
    cap =
        (BigInt.from(lease.rent) *
                BigInt.from(policy.bps) ~/
                BigInt.from(10000))
            .toInt();
  }
  final OwnerTenancy lease;
  final RentLedger entry;
  final PropertyPolicy policy;
  late final int version, amount, cap;
  String? get blocked => policy.automatic
      ? 'This policy handles fees automatically.'
      : amount == 0
      ? 'The agreement has no late fee.'
      : amount > cap
      ? 'The agreed fee exceeds the cap.'
      : null;
  String get fingerprint => [
    lease.id,
    lease.title,
    lease.propertyId,
    lease.agreement,
    lease.currency,
    entry.row.id,
    entry.start,
    entry.end,
    policy.approved,
    policy.version,
    version,
    amount,
    cap,
  ].join('|');
}

extension TenancyGateway on Gateway {
  static const base = '/api/v1/owner';
  Future<RentFeeReview> feeReview(
    Session s,
    OwnerTenancy lease,
    RentLedger entry,
  ) async {
    if (entry.row.tenancy != lease.id ||
        entry.row.status != 'OVERDUE' ||
        entry.row.kind != 'RENT') {
      throw Problem.invalid;
    }
    final token = await _ownerBearer(s);
    Future<Map<String, dynamic>> get(String route) =>
        _request('$base/$route', method: 'GET', bearer: token);
    final current = OwnerTenancy(await get('tenancies/${lease.id}'));
    if (current.id != lease.id ||
        current.agreement != lease.agreement ||
        current.propertyId != lease.propertyId) {
      throw Problem.contract;
    }
    final due = RentLedger(
      await get('rent-obligations/${entry.row.id}'),
      current,
      entry.row,
    );
    final rules = PropertyPolicy(
      await get('properties/${current.propertyId}/legal-policy'),
    );
    final agreement = LeaseAgreement(
      await get('agreements/${current.agreement}'),
    );
    return RentFeeReview(current, due, rules, agreement);
  }

  Future<RentDue> assessFee(
    Session s,
    RentFeeReview review,
    String intent,
  ) async {
    if (review.blocked != null) throw Problem.invalid;
    final fresh = await feeReview(s, review.lease, review.entry);
    if (fresh.blocked != null || review.fingerprint != fresh.fingerprint) {
      throw Problem.invalid;
    }
    final entry = fresh.entry;
    final raw = await _request(
      '$base/rent-obligations/${entry.row.id}/late-fee',
      bearer: await _ownerBearer(s),
      key: intent,
      body: {},
    );
    final fee = RentDue(raw, fresh.lease.id);
    if (fee.id == entry.row.id ||
        fee.kind != 'LATE_FEE' ||
        fee.currency != fresh.lease.currency ||
        fee.amount != fresh.amount ||
        _day(raw, 'period_start') != entry.start ||
        _day(raw, 'period_end') != entry.end) {
      throw Problem.contract;
    }
    return fee;
  }

  Future<RentLedger> rentHistory(
    Session s,
    OwnerTenancy lease,
    RentDue due,
  ) async => RentLedger(
    await _request(
      '$base/rent-obligations/${due.id}',
      method: 'GET',
      bearer: await _ownerBearer(s),
    ),
    lease,
    due,
  );
  Future<RentDue> rentDecision(
    Session s,
    OwnerTenancy lease,
    RentLedger ledger,
    String action,
    String reason,
    String intent,
  ) async {
    if (!ledger.choices.contains(action) ||
        !RegExp(r'^[A-Z][A-Z0-9_]{1,63}$').hasMatch(reason)) {
      throw Problem.invalid;
    }
    final due = ledger.row;
    if (due.tenancy != lease.id) throw Problem.invalid;
    final result = RentDue(
      await _request(
        '$base/rent-obligations/${due.id}/decision',
        bearer: await _ownerBearer(s),
        key: intent,
        body: {'action': action, 'reason_code': reason},
      ),
      lease.id,
    );
    if (result.id != due.id || result.currency != due.currency) {
      throw Problem.contract;
    }
    return result;
  }

  Future<Object> tenancySection(
    Session s,
    OwnerTenancy lease,
    LeasePanel section,
  ) async {
    final suffix = switch (section) {
      LeasePanel.policy => 'properties/${lease.propertyId}/legal-policy',
      LeasePanel.notices => 'notices',
      LeasePanel.deposit => 'deposit',
      LeasePanel.access => 'keys',
      LeasePanel.arrival => 'move-in-checklist',
      LeasePanel.departure => 'move-out-checklist',
      LeasePanel.renewals => 'renewals',
      LeasePanel.moveOut => 'move-out',
    };
    final list =
        section == LeasePanel.notices ||
        section == LeasePanel.access ||
        section == LeasePanel.renewals;
    final raw = await _request(
      section == LeasePanel.policy
          ? '$base/$suffix'
          : '$base/tenancies/${lease.id}/$suffix',
      method: 'GET',
      bearer: await _ownerBearer(s),
      paginated: list,
    );
    return switch (section) {
      LeasePanel.policy => PropertyPolicy(raw),
      LeasePanel.notices => _leaseList(
        raw['data'],
      ).map((v) => TenancyNotice(v, lease.id)).toList(),
      LeasePanel.deposit => HeldDeposit(raw, lease),
      LeasePanel.access => _leaseList(
        raw['data'],
      ).map(AccessRecord.new).toList(),
      LeasePanel.renewals => _leaseList(
        raw['data'],
      ).map((v) => RenewalRecord(v, lease.id)).toList(),
      LeasePanel.arrival || LeasePanel.departure => InspectionRecord(
        raw,
        lease.id,
        section == LeasePanel.departure,
      ),
      LeasePanel.moveOut => MoveOutRecord(raw, lease.id),
    };
  }

  Future<OwnerTenancy> updateTenancy(
    Session s,
    OwnerTenancy lease,
    LeaseTask task,
    Map<String, dynamic> body,
    String intent, {
    String? target,
  }) async {
    if ((task == LeaseTask.respond || task == LeaseTask.returnItem) &&
        !uuidV7.hasMatch(target ?? '')) {
      throw Problem.invalid;
    }
    if ([LeaseTask.moveIn, LeaseTask.cancel].contains(task) &&
        lease.status != 'PENDING_MOVE_IN') {
      throw Problem.invalid;
    }
    if (task == LeaseTask.settle || task == LeaseTask.concede) {
      if (lease.depositHandling != 'PLATFORM' ||
          !uuidV7.hasMatch(target ?? '')) {
        throw Problem.invalid;
      }
      final deposit =
          await tenancySection(s, lease, LeasePanel.deposit) as HeldDeposit;
      if (deposit.id != target) throw Problem.contract;
    }
    final responds = [
      LeaseTask.issueNotice,
      LeaseTask.delivery,
      LeaseTask.acknowledge,
    ].contains(task);
    if (responds) {
      if (!uuidV7.hasMatch(target ?? '')) throw Problem.invalid;
      final rows =
          await tenancySection(s, lease, LeasePanel.notices)
              as List<TenancyNotice>;
      if (!rows.any((v) => v.id == target && v.permits(task))) {
        throw Problem.invalid;
      }
    }
    if (task == LeaseTask.respond) {
      final rows =
          await tenancySection(s, lease, LeasePanel.renewals)
              as List<RenewalRecord>;
      if (!rows.any((v) => v.id == target)) throw Problem.invalid;
    }
    final suffix = switch (task) {
      LeaseTask.draftNotice => 'notices',
      LeaseTask.issueNotice => 'notices/$target/issue',
      LeaseTask.delivery => 'notices/$target/delivery',
      LeaseTask.acknowledge => 'notices/$target/acknowledge',
      LeaseTask.settle => 'deposit/settlement',
      LeaseTask.concede => 'deposit/concede',
      LeaseTask.moveIn => 'move-in',
      LeaseTask.cancel => 'cancel',
      LeaseTask.issue => 'keys',
      LeaseTask.returnItem => 'keys/$target/return',
      LeaseTask.arrivalItem => 'move-in-checklist/items',
      LeaseTask.arrivalSubmit => 'move-in-checklist/submit',
      LeaseTask.departureItem => 'move-out-checklist/items',
      LeaseTask.departureSubmit => 'move-out-checklist/submit',
      LeaseTask.renew => 'renewal',
      LeaseTask.respond => 'renewals/$target/response',
      LeaseTask.moveOut => 'move-out',
    };
    final path = responds || task == LeaseTask.respond
        ? '$base/$suffix'
        : '$base/tenancies/${lease.id}/$suffix';
    final raw = await _request(
      path,
      bearer: await _ownerBearer(s),
      key: intent,
      body: body,
    );
    switch (task) {
      case LeaseTask.draftNotice:
      case LeaseTask.issueNotice:
      case LeaseTask.acknowledge:
      case LeaseTask.delivery:
        final n = TenancyNotice(raw, lease.id);
        if (responds && n.id != target) throw Problem.contract;
      case LeaseTask.settle:
      case LeaseTask.concede:
        if (HeldDeposit(raw, lease).id != target) throw Problem.contract;
      case LeaseTask.moveIn:
      case LeaseTask.cancel:
        final result = OwnerTenancy(raw);
        if (result.id != lease.id ||
            result.propertyId != lease.propertyId ||
            result.status != (task == LeaseTask.moveIn ? 'ACTIVE' : 'ENDED')) {
          throw Problem.contract;
        }
        return result;
      case LeaseTask.issue:
      case LeaseTask.returnItem:
        final result = AccessRecord(raw);
        if (task == LeaseTask.returnItem &&
            (result.id != target || result.returned == null)) {
          throw Problem.contract;
        }
      case LeaseTask.arrivalItem:
      case LeaseTask.departureItem:
      case LeaseTask.arrivalSubmit:
      case LeaseTask.departureSubmit:
        InspectionRecord(
          raw,
          lease.id,
          [LeaseTask.departureItem, LeaseTask.departureSubmit].contains(task),
        );
      case LeaseTask.renew:
      case LeaseTask.respond:
        final result = RenewalRecord(raw, lease.id);
        if (task == LeaseTask.respond && result.id != target) {
          throw Problem.contract;
        }
      case LeaseTask.moveOut:
        MoveOutRecord(raw, lease.id);
    }
    return await record(s, OwnerTool.leases, lease) as OwnerTenancy;
  }
}
