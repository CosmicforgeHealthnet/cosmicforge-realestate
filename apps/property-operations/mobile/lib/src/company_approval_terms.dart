part of 'gateway.dart';

class CompanyApprovalTerms {
  CompanyApprovalTerms(
    InboxRow raw,
    MemberAuthority m, {
    bool receipt = false,
    String? grantProperty,
  }) {
    final data = receipt ? _object(raw['approval']) : raw;
    final scope = _object(data['scope']), policy = _object(data['policy']);
    final grant = grantProperty != null;
    if (scope['id'] != (grantProperty ?? m.org) ||
        scope['organisation_id'] != m.org ||
        scope['kind'] != (grant ? 'PROPERTY' : 'COMPANY') ||
        policy['organisation_id'] != m.org ||
        policy['risk'] != 'HIGH' ||
        policy['action'] !=
            (grant
                ? 'PROFESSIONAL_DATA_ROOM_GRANT'
                : 'COMMERCIAL_EXPENSE_APPROVAL') ||
        policy['distinct_across_levels'] != true ||
        policy['separation_of_duties'] != true) {
      throw Problem.contract;
    }
    levels = _leaseList(policy['levels']);
    if (levels.isEmpty ||
        !grant && !levels.any((l) => l['capability'] == 'finance:approve') ||
        levels.length > 10 ||
        levels.any(
          (l) =>
              _text(l, 'capability').isEmpty ||
              l['require_mfa'] != true ||
              _revision(l, 'count') > 20,
        )) {
      throw Problem.contract;
    }
    id = _id(policy, 'id');
    version = _revision(policy, 'version');
    digest = _text(raw, 'operation_digest');
    if (!RegExp(r'^[0-9a-f]{64}$').hasMatch(digest)) throw Problem.contract;
    if (receipt) {
      if (data['requester_id'] != m.actor) throw Problem.denied;
      request = _id(data, 'id');
      state = _text(data, 'state');
      if (grant) {
        if (state != 'PENDING') throw Problem.contract;
        deadline = DateTime.tryParse(_text(data, 'deadline'));
        if (deadline == null) throw Problem.contract;
      }
    } else if (data['required'] != true) {
      throw Problem.contract;
    }
  }
  late final String id, digest;
  late final int version;
  late final List<InboxRow> levels;
  String? request, state;
  DateTime? deadline;
  bool matches(CompanyApprovalTerms previous) =>
      id == previous.id &&
      version == previous.version &&
      digest == previous.digest;
}
