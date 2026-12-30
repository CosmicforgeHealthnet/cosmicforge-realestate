part of 'gateway.dart';

enum OwnerTool {
  listings('Listings', 'listings', [
    'DRAFT',
    'READY_FOR_REVIEW',
    'PUBLISHED',
    'PAUSED',
    'WITHDRAWN',
    'ARCHIVED',
  ]),
  inquiries('Enquiries', 'inquiries', [
    'NEW',
    'ACKNOWLEDGED',
    'QUALIFIED',
    'VIEWING',
    'APPLICATION',
    'OFFER',
    'BOOKING',
    'CLOSED_WON',
    'CLOSED_LOST',
  ]),
  viewings('Viewings', 'viewings', [
    'REQUESTED',
    'CONFIRMED',
    'CHECKED_IN',
    'COMPLETED',
    'RESCHEDULED',
    'CANCELLED',
    'NO_SHOW',
  ]),
  applications('Applications', 'applications', [
    'DRAFT',
    'RECEIVED',
    'SUBMITTED',
    'UNDER_REVIEW',
    'INFO_REQUESTED',
    'APPROVED',
    'CONDITIONAL',
    'DECLINED',
    'WAITLISTED',
    'WITHDRAWN',
    'EXPIRED',
    'APPEAL',
    'HUMAN_REVIEW',
  ]),
  agreements('Agreements', 'agreements', [
    'DRAFT',
    'REVIEW',
    'SIGNING',
    'FULLY_SIGNED',
    'EFFECTIVE',
    'CANCELLED',
  ]),
  leases('Tenancies', 'tenancies', [
    'PENDING_MOVE_IN',
    'ACTIVE',
    'RENEWAL_PENDING',
    'TERMINATION_PENDING',
    'MOVE_OUT_PENDING',
    'ENDED',
  ]),
  stays('Reservations', 'shortlet/bookings', [
    'HOLD',
    'PENDING_APPROVAL',
    'PENDING_PAYMENT',
    'CONFIRMED',
    'CHECKED_IN',
    'CHECKED_OUT',
    'COMPLETED',
    'CANCELLED',
    'NO_SHOW',
    'DISPUTED',
  ]),
  maintenance('Maintenance', 'maintenance', [
    'OPEN',
    'TRIAGED',
    'QUOTING',
    'APPROVAL_PENDING',
    'APPROVED',
    'ASSIGNED',
    'IN_PROGRESS',
    'COMPLETION_REVIEW',
    'COMPLETED',
    'REWORK',
    'CANCELLED',
    'DISPUTED',
  ]);

  const OwnerTool(this.label, this.path, this.statuses);
  final String label, path;
  final List<String> statuses;
}

int _integer(Map<String, dynamic> o, String key) {
  final v = o[key];
  if (v is! int) throw Problem.contract;
  return v;
}

String _currency(Map<String, dynamic> o) {
  final v = _text(o, 'currency');
  if (!RegExp(r'^[A-Z]{3}$').hasMatch(v)) throw Problem.contract;
  return v;
}

String _day(Map<String, dynamic> o, String key) {
  final v = _text(o, key);
  final date = DateTime.tryParse(v);
  if (date == null || date.toIso8601String().split('T').first != v) {
    throw Problem.contract;
  }
  return v;
}

String _optional(Map<String, dynamic> o, String key) {
  final v = o[key];
  if (v == null) return '';
  if (v is! String) throw Problem.contract;
  return v;
}

sealed class OperationRecord {
  OperationRecord(Map<String, dynamic> raw)
    : id = _id(raw, 'id'),
      propertyId = _id(raw, 'property_id'),
      status = _text(raw, 'status');
  final String id, propertyId, status;
  String get title;
  static OperationRecord from(
    OwnerTool section,
    Map<String, dynamic> raw, {
    bool detail = false,
  }) => switch (section) {
    OwnerTool.inquiries => Inquiry(raw),
    OwnerTool.viewings => Viewing(raw),
    OwnerTool.applications => RentalApplication(raw),
    OwnerTool.listings => OwnerListing(raw, detail: detail),
    OwnerTool.agreements => LeaseAgreement(raw),
    OwnerTool.leases => OwnerTenancy(raw),
    OwnerTool.stays => Stay(raw),
    OwnerTool.maintenance => MaintenanceTicket(raw),
  };
}

const listingTypes = [
  'RENT_LONG_TERM',
  'SALE',
  'SHORT_LET',
  'COMMERCIAL_LEASE',
  'LAND_LEASE',
];
const pricePeriods = ['MONTH', 'YEAR', 'NIGHT', 'TOTAL'];
const paymentCycles = [
  'MONTHLY',
  'QUARTERLY',
  'BIANNUAL',
  'ANNUAL',
  'PER_STAY',
  'ONE_TIME',
];
const maintenancePriorities = ['LOW', 'NORMAL', 'HIGH', 'EMERGENCY'];

enum ListingAction {
  publish('PUBLISHED'),
  pause('PAUSED'),
  withdraw('WITHDRAWN'),
  archive('ARCHIVED');

  const ListingAction(this.next);
  final String next;
}

class OwnerListing extends OperationRecord {
  OwnerListing(Map<String, dynamic> raw, {required bool detail})
    : title = detail ? _text(raw, 'title') : _optional(raw, 'title'),
      description = _optional(raw, 'description'),
      type = _optional(raw, 'transaction_type'),
      details = raw['details'] == null ? {} : _object(raw['details']),
      version = detail ? _revision(raw, 'version') : null,
      super(raw) {
    if (detail) {
      final images = raw['media'] ?? [];
      if (images is! List) {
        throw Problem.contract;
      }
      final sorted = images.map(_object).toList()
        ..sort((a, b) {
          if ((a['is_cover'] == true) != (b['is_cover'] == true)) {
            return a['is_cover'] == true ? -1 : 1;
          }
          return _integer(a, 'position').compareTo(_integer(b, 'position'));
        });
      media = sorted.map((row) => _id(row, 'media_id')).toList();
      final states = raw['allowed_next_statuses'];
      if (states is! List || states.any((v) => v is! String)) {
        throw Problem.contract;
      }
      actions = ListingAction.values.where((a) {
        if (a != ListingAction.publish) {
          return states.contains(a.next);
        }
        // The publish command performs the intermediate draft review atomically.
        return raw['pause_source'] != 'ADMIN' &&
            (states.contains(a.next) ||
                (status == 'DRAFT' && states.contains('READY_FOR_REVIEW')));
      }).toList();
    }
  }
  @override
  final String title;
  final String type, description;
  final Map<String, dynamic> details;
  final int? version;
  List<String> media = const [];
  List<ListingAction> actions = const [];
}

class ListingPrice {
  ListingPrice(Map<String, dynamic> raw, String expected)
    : version = _integer(raw, 'version') {
    if (version < 0 ||
        _id(raw, 'listing_id') != expected ||
        !raw.containsKey('active')) {
      throw Problem.contract;
    }
    if (raw['active'] != null) {
      final a = _object(raw['active']);
      amount = _revision(a, 'base_amount_minor');
      currency = _currency(a);
      period = _text(a, 'base_period');
      cycle = _text(a, 'payment_cycle');
      if (!pricePeriods.contains(period) || !paymentCycles.contains(cycle)) {
        throw Problem.contract;
      }
    }
  }
  final int version;
  int? amount;
  String? currency, period, cycle;
}

class ListingPreview {
  ListingPreview(Map<String, dynamic> raw)
    : canPublish = raw['publishable'] == true,
      title = _text(_object(raw['snapshot']), 'title'),
      description = _optional(_object(raw['snapshot']), 'description') {
    final items = raw['problems'];
    if (items is! List || raw['publishable'] is! bool) throw Problem.contract;
    problems = items.map((e) => _text(_object(e), 'message')).toList();
  }
  final bool canPublish;
  final String title, description;
  late final List<String> problems;
}

class OwnerTenancy extends OperationRecord {
  OwnerTenancy(Map<String, dynamic> raw)
    : title = _text(raw, 'tenant_display_name'),
      agreement = _id(raw, 'agreement_id'),
      customer = raw['customer_ref_id'] == null
          ? null
          : _id(raw, 'customer_ref_id'),
      depositHandling = _optional(raw, 'deposit_handling'),
      start = _day(raw, 'start_date'),
      end = raw['end_date'] == null ? null : _day(raw, 'end_date'),
      frequency = _text(raw, 'frequency'),
      currency = _currency(raw),
      rent = _integer(raw, 'rent_minor'),
      fees = _integer(raw, 'recurring_fees_minor'),
      super(raw) {
    if (raw['outstanding'] != null) {
      final balance = _object(raw['outstanding']);
      outstanding = _integer(balance, 'outstanding_minor');
      count = _integer(balance, 'open_obligations');
    }
  }
  @override
  final String title;
  final String start, agreement, frequency, currency, depositHandling;
  final String? customer;
  final String? end;
  final int rent, fees;
  int? outstanding, count;
}

class RentDue {
  RentDue(Map<String, dynamic> raw, this.tenancy)
    : id = _id(raw, 'id'),
      kind = _text(raw, 'kind'),
      status = _text(raw, 'status'),
      due = _day(raw, 'due_date'),
      currency = _currency(raw),
      amount = _integer(raw, 'amount_minor'),
      paid = _integer(raw, 'paid_minor'),
      refunded = _integer(raw, 'refunded_minor') {
    if (_id(raw, 'tenancy_id') != tenancy) throw Problem.contract;
  }
  final String id, kind, status, due, currency, tenancy;
  final int amount, paid, refunded;
}

class Stay extends OperationRecord {
  Stay(super.raw)
    : listing = _id(raw, 'listing_id'),
      arrival = _day(raw, 'check_in'),
      departure = _day(raw, 'check_out'),
      guests = _integer(raw, 'guests'),
      inAt = _optional(raw, 'checked_in_at'),
      outAt = _optional(raw, 'checked_out_at'),
      version = _revision(raw, 'version'),
      currency = _currency(raw),
      collection = _text(raw, 'payment_collection'),
      total = _integer(raw, 'total_minor'),
      paid = _integer(raw, 'paid_minor'),
      due = _integer(raw, 'refund_due_minor'),
      refunded = _integer(raw, 'refunded_minor'),
      extra = _integer(raw, 'extensions_total_minor'),
      refundStatus = _optional(raw, 'refund_status'),
      people = _leaseList(raw['guest_list'] ?? []) {
    for (final guest in people) {
      _text(guest, 'display_name');
      _text(guest, 'verification_status');
    }
    if ([total, paid, due, refunded, extra].any((n) => n < 0)) {
      throw Problem.contract;
    }
  }
  final int version, total, paid, due, refunded, extra;
  final List<Map<String, dynamic>> people;
  final String currency, collection, refundStatus;
  final String listing, arrival, departure, inAt, outAt;
  final int guests;
  @override
  String get title => '$arrival – $departure';
}

class MaintenanceTicket extends OperationRecord {
  MaintenanceTicket(super.raw)
    : title = _text(raw, 'title'),
      description = _text(raw, 'description'),
      priority = _text(raw, 'priority'),
      category = _text(raw, 'category'),
      responsibility = _text(raw, 'responsibility'),
      created = _text(raw, 'created_at'),
      version = _revision(raw, 'version'),
      currency = _currency(raw),
      budget = raw['budget_minor'] == null
          ? null
          : _integer(raw, 'budget_minor'),
      sourcing = _optional(raw, 'sourcing'),
      note = _optional(raw, 'responsibility_note'),
      contextId = _optional(raw, 'cfmeet_context_id'),
      asset = _optional(raw, 'asset_id'),
      source = _optional(raw, 'warranty_of_request_id'),
      cancelReason = _optional(raw, 'cancel_reason'),
      quotes = _leaseList(raw['quotes'] ?? []),
      approvals = _leaseList(raw['approvals'] ?? []),
      job = raw['job'] == null ? null : _object(raw['job']),
      warranty = raw['warranty'] == null ? null : _object(raw['warranty']) {
    for (final q in quotes) {
      _id(q, 'id');
      _text(q, 'scope');
      _text(q, 'status');
      _integer(q, 'warranty_days');
      if (_currency(q) != currency || _integer(q, 'amount_minor') <= 0) {
        throw Problem.contract;
      }
    }
    if (job case final j?) {
      _id(j, 'id');
      _text(j, 'payment_collection');
      _text(j, 'status');
      if (_currency(j) != currency ||
          _integer(j, 'amount_minor') < 0 ||
          _integer(j, 'paid_minor') < 0) {
        throw Problem.contract;
      }
      _leaseList(j['events'] ?? []);
    }
  }
  final int version;
  final int? budget;
  final String currency, sourcing, note, contextId, asset, source, cancelReason;
  final List<Map<String, dynamic>> quotes, approvals;
  final Map<String, dynamic>? job, warranty;
  @override
  final String title;
  final String description, priority, category, responsibility, created;
}

typedef OwnerPage<T> = ({List<T> rows, String? next});

extension OperationsGateway on Gateway {
  static const _owner = '/api/v1/owner';
  Future<OwnerPage<T>> _records<T>(
    Session account,
    String path,
    T Function(Map<String, dynamic>) parse,
    String? cursor, {
    String? status,
  }) async {
    final data = await _request(
      '$_owner/$path',
      method: 'GET',
      bearer: await _ownerBearer(account),
      filters: {'limit': 20, 'status': ?status, 'cursor': ?cursor},
      paginated: true,
    );
    final page = _object(data['page']), items = data['data'];
    final next = page['has_more'] == true ? _text(page, 'next_cursor') : null;
    if (items is! List ||
        (items.length > 20 && !path.endsWith('/rent-obligations')) ||
        page['has_more'] is! bool ||
        next != null && (next.length > 512 || next == cursor)) {
      throw Problem.contract;
    }
    return (
      rows: items.map((item) => parse(_object(item))).toList(),
      next: next,
    );
  }

  Future<OwnerPage<OperationRecord>> records(
    Session account,
    OwnerTool tool, {
    String? cursor,
    String? status,
  }) {
    if (status != null && !tool.statuses.contains(status)) {
      throw Problem.invalid;
    }
    return _records(
      account,
      tool.path,
      (raw) {
        final row = OperationRecord.from(tool, raw);
        if (status != null && row.status != status) throw Problem.contract;
        return row;
      },
      cursor,
      status: status,
    );
  }

  Future<OwnerPage<RentDue>> obligations(
    Session account,
    String tenancy, {
    String? cursor,
  }) {
    if (!uuidV7.hasMatch(tenancy)) throw Problem.invalid;
    return _records(
      account,
      'tenancies/$tenancy/rent-obligations',
      (raw) => RentDue(raw, tenancy),
      cursor,
    );
  }

  Future<OperationRecord> record(
    Session account,
    OwnerTool tool,
    OperationRecord row,
  ) async {
    final raw = await _request(
      '$_owner/${tool.path}/${row.id}',
      method: 'GET',
      bearer: await _ownerBearer(account),
    );
    final result = OperationRecord.from(tool, raw, detail: true);
    if ((row is RentalApplication &&
            (result is! RentalApplication ||
                row.listing != result.listing ||
                row.customer != result.customer)) ||
        (row is Viewing &&
            (result is! Viewing ||
                row.listing != result.listing ||
                row.customer != result.customer)) ||
        (row is LeaseAgreement &&
            (result is! LeaseAgreement ||
                result.offer != row.offer ||
                result.kind != row.kind)) ||
        result.id != row.id ||
        result.propertyId != row.propertyId ||
        (row is Inquiry &&
            (result is! Inquiry ||
                row.listing != result.listing ||
                row.customer != result.customer))) {
      throw Problem.contract;
    }
    return result;
  }

  Future<OperationRecord> createRecord(
    Session account,
    OwnerTool tool,
    String property,
    Map<String, dynamic> draft,
    String key,
  ) async {
    if (!uuidV7.hasMatch(property) ||
        !(tool == OwnerTool.listings || tool == OwnerTool.maintenance)) {
      throw Problem.invalid;
    }
    final data = await _request(
      '$_owner/${tool.path}',
      bearer: await _ownerBearer(account),
      key: key,
      body: {...draft, 'property_id': property},
    );
    final result = OperationRecord.from(tool, data, detail: true);
    if (result.propertyId != property) throw Problem.contract;
    return result;
  }

  Future<OwnerListing> reviseListing(
    Session account,
    OwnerListing listing, {
    String? title,
    String? description,
    ListingAction? action,
    Map<String, dynamic>? details,
    String? key,
  }) async {
    if (listing.version == null ||
        (action != null &&
            (!listing.actions.contains(action) || key == null))) {
      throw Problem.invalid;
    }
    final path = '$_owner/listings/${listing.id}';
    final data = await _request(
      action == null ? path : '$path/${action.name}',
      method: action == null ? 'PATCH' : 'POST',
      bearer: await _ownerBearer(account),
      key: key,
      version: action == null ? listing.version : null,
      body: action == null
          ? {'title': title, 'description': description, 'details': ?details}
          : {},
    );
    final result = OwnerListing(data, detail: true);
    if (result.id != listing.id || result.propertyId != listing.propertyId) {
      throw Problem.contract;
    }
    return result;
  }

  Future<ListingPrice> price(
    Session account,
    OwnerListing listing, {
    int? version,
    Map<String, dynamic>? change,
  }) async {
    if ((version == null) != (change == null)) throw Problem.invalid;
    return ListingPrice(
      await _request(
        '$_owner/listings/${listing.id}/pricing',
        method: change == null ? 'GET' : 'PUT',
        bearer: await _ownerBearer(account),
        body: change,
        version: version,
      ),
      listing.id,
    );
  }

  Future<ListingPreview> preview(Session account, OwnerListing listing) async =>
      ListingPreview(
        await _request(
          '$_owner/listings/${listing.id}/preview',
          bearer: await _ownerBearer(account),
          body: {},
        ),
      );
}
