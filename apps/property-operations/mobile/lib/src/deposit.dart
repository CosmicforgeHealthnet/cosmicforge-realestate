part of 'gateway.dart';

class DepositLine {
  DepositLine(this.code, this.description, this.minor, this.media) {
    if (!RegExp(r'^[A-Z][A-Z0-9_]{1,63}$').hasMatch(code) ||
        description.trim().isEmpty ||
        description.length > 500 ||
        minor < 1 ||
        media.isEmpty ||
        media.length > 10 ||
        media.any((v) => !uuidV7.hasMatch(v))) {
      throw Problem.invalid;
    }
  }
  final String code, description;
  final int minor;
  final List<String> media;
  Map<String, dynamic> toJson() => {
    'code': code,
    'description': description,
    'amount_minor': minor,
    'media_ids': media,
  };
}

class HeldDeposit {
  HeldDeposit(Map<String, dynamic> raw, OwnerTenancy lease)
    : id = _id(raw, 'id'),
      status = _text(raw, 'status'),
      currency = _currency(raw),
      amount = _revision(raw, 'amount_minor'),
      funded = _integer(raw, 'funded_minor'),
      disputed = _integer(raw, 'disputed_minor'),
      released = _integer(raw, 'released_minor'),
      proposed = _integer(raw, 'deduction_total_minor'),
      days = _revision(raw, 'release_due_days'),
      due = _optional(raw, 'response_due_at'),
      response = _optional(raw, 'tenant_response'),
      award = raw['resolution_owner_minor'] == null
          ? null
          : _integer(raw, 'resolution_owner_minor'),
      lines = _leaseList(raw['deductions'] ?? [])
          .map(
            (v) => DepositLine(
              _text(v, 'code'),
              _text(v, 'description'),
              _revision(v, 'amount_minor'),
              (v['media_ids'] is List
                  ? (v['media_ids'] as List).whereType<String>().toList()
                  : <String>[]),
            ),
          )
          .toList() {
    if (lease.currency != currency ||
        lease.depositHandling != 'PLATFORM' ||
        [funded, disputed, released, proposed].any((n) => n < 0) ||
        proposed > amount) {
      throw Problem.contract;
    }
  }
  final String id, status, currency, due, response;
  final int amount, funded, disputed, released, proposed, days;
  final int? award;
  final List<DepositLine> lines;
  bool get canConcede => status == 'DISPUTED' && award == null;
  Map<String, dynamic> proposal(List<DepositLine> deductions) {
    if (status != 'HELD' ||
        deductions.length > 50 ||
        deductions.fold<int>(0, (n, d) => n + d.minor) > amount) {
      throw Problem.invalid;
    }
    return {'deductions': deductions.map((d) => d.toJson()).toList()};
  }
}
