import 'dart:convert';
import 'package:url_launcher/url_launcher.dart' show launchUrl, LaunchMode;
import 'owner_grants.dart';
import 'package:intl/intl.dart' show NumberFormat;
import 'package:flutter/material.dart';
import 'package:file_picker/file_picker.dart';
import 'gateway.dart';
import 'security_proof.dart';
import 'evidence_review.dart';
import 'package:dio/dio.dart';
import 'models.dart';
import 'portfolio_home.dart';
import 'professional_guide.dart';
import 'session_controller.dart';

part 'listing_market.dart';
part 'listing_controls.dart';
part 'rental_controls.dart';
part 'agreement_controls.dart';
part 'sale_room.dart';
part 'closing.dart';
part 'transfers.dart';
part 'rights.dart';
part 'managers.dart';
part 'manager_directory.dart';
part 'manager_agreements.dart';
part 'manager_oversight.dart';
part 'disputes.dart';
part 'utility_ledger.dart';
part 'service_charges.dart';
part 'repair_controls.dart';
part 'stay_controls.dart';
part 'host_controls.dart';
part 'property_claims.dart';
part 'tenancy_controls.dart';
part 'deposit_controls.dart';
part 'notice_controls.dart';
part 'agreement_editor.dart';
part 'viewing_controls.dart';
part 'inquiry_controls.dart';
part 'viewing_slots.dart';
part 'listing_photos.dart';

class OwnerOperations extends StatefulWidget {
  const OwnerOperations({
    super.key,
    required this.tool,
    required this.picking,
    required this.session,
    required this.api,
    this.status,
  });
  final OwnerTool tool;
  final ValueChanged<bool> picking;
  final SessionController session;
  final Gateway api;
  final String? status;
  @override
  State<OwnerOperations> createState() => _OwnerOperationsState();
}

class _OwnerOperationsState extends State<OwnerOperations> {
  late String? status = widget.status;
  OwnerTool get tool => widget.tool;
  Gateway get api => widget.api;
  OwnerPage<OperationRecord>? page;
  OwnerPage<RentDue>? dues;
  OperationRecord? detail;
  VoidCallback? cancel;
  bool busy = false, choosing = false;
  int shown = 20;
  String? notice, cursor, rentCursor, propertyCursor;
  final history = <String?>[],
      rentHistory = <String?>[],
      properties = <String?>[];
  ({List<OwnerRecord> items, String? cursor})? choices;
  OwnerRecord? property;
  final title = TextEditingController(),
      description = TextEditingController(),
      category = TextEditingController();
  String transaction = listingTypes.first, priority = 'NORMAL';
  String? intent, request;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  @override
  void dispose() {
    cancel?.call();
    for (final c in [title, description, category]) {
      c.dispose();
    }
    super.dispose();
  }

  Future<T?> run<T>(Future<T> Function(Session) action) async {
    if (busy || !mounted) return null;
    setState(() {
      busy = true;
      if (detail == null) notice = null;
    });
    await widget.session.waitUntilIdle();
    if (!mounted) return null;
    final result = await widget.session.workspaceRequest(action);
    if (!mounted) return null;
    setState(() => busy = false);
    return result;
  }

  String keyFor(Object payload) {
    final fingerprint = jsonEncode(payload);
    if (request != fingerprint) {
      intent = api.newIntent();
      request = fingerprint;
    }
    return intent!;
  }

  Future<void> load() async {
    final result = await run(
      (s) => api.records(s, tool, status: status, cursor: cursor),
    );
    if (result != null) setState(() => page = result);
  }

  void reset() {
    if (busy) return;
    setState(() {
      page = null;
      detail = null;
      property = null;
      choosing = false;
      choices = null;
      dues = null;
      rentCursor = null;
      rentHistory.clear();
      propertyCursor = null;
      properties.clear();
    });
    load();
  }

  Future<void> open(OperationRecord row) async {
    final record = await run((s) => api.record(s, tool, row));
    if (record != null) {
      setState(() {
        detail = record;
        dues = null;
        rentCursor = null;
        rentHistory.clear();
      });
    }
  }

  Future<void> obligations(OwnerTenancy lease) async {
    final result = await run(
      (s) => api.obligations(s, lease.id, cursor: rentCursor),
    );
    if (result != null) {
      setState(() {
        dues = result;
        shown = 20;
      });
    }
  }

  Future<void> choose() async {
    setState(() {
      choosing = true;
      choices = null;
    });
    final result = await run(
      (s) => api.ownerProperties(s, cursor: propertyCursor),
    );
    if (result != null) setState(() => choices = result);
  }

  bool get listing => tool == OwnerTool.listings;
  Future<void> create() async {
    final target = property!;
    final name = title.text.trim(),
        copy = description.text.trim(),
        kind = category.text.trim().toUpperCase();
    if (name.length < (listing ? 5 : 1) ||
        (!listing &&
            (copy.isEmpty ||
                !RegExp(r'^[A-Z][A-Z0-9_]{1,39}$').hasMatch(kind)))) {
      setState(
        () => notice = listing
            ? 'Use at least five characters for the title.'
            : 'Enter a title, description and category such as PLUMBING.',
      );
      return;
    }
    final draft = {
      'title': name,
      'description': copy,
      if (listing) 'transaction_type': transaction,
      if (!listing) ...{'category': kind, 'priority': priority},
    };
    final key = keyFor([target.id, draft]);
    final record = await run(
      (s) => api.createRecord(s, tool, target.id, draft, key),
    );
    if (record == null) return;
    setState(() {
      intent = null;
      request = null;
      choosing = false;
      property = null;
      choices = null;
      detail = record;
      notice = listing
          ? 'Listing draft saved.'
          : 'Maintenance request recorded.';
    });
  }

  Widget pager(
    List<String?> stack,
    String? current,
    String? next,
    ValueChanged<String?> go,
  ) => Row(
    mainAxisAlignment: MainAxisAlignment.spaceBetween,
    children: [
      TextButton(
        onPressed: busy || stack.isEmpty ? null : () => go(stack.removeLast()),
        child: const Text('Previous'),
      ),
      Text('Page ${stack.length + 1}'),
      TextButton(
        onPressed:
            busy || next == null || stack.contains(next) || current == next
            ? null
            : () {
                stack.add(current);
                go(next);
              },
        child: const Text('Next'),
      ),
    ],
  );
  Widget metadata(String label, String text) => Padding(
    padding: const EdgeInsets.only(bottom: 14),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(label, style: Theme.of(context).textTheme.labelLarge),
        SelectableText(text),
      ],
    ),
  );
  List<Widget> browse() => [
    if (listing ||
        tool == OwnerTool.maintenance ||
        tool == OwnerTool.agreements)
      FilledButton.icon(
        onPressed: busy
            ? null
            : () {
                title.clear();
                description.clear();
                category.clear();
                choose();
              },
        icon: const Icon(Icons.add),
        label: Text(
          tool == OwnerTool.agreements
              ? 'Create agreement'
              : listing
              ? 'Create listing'
              : 'Report a repair',
        ),
      ),
    const SizedBox(height: 12),
    _Choice(
      label: 'Status',
      choices: ['ALL', ...tool.statuses],
      value: status ?? 'ALL',
      onChanged: (v) {
        setState(() {
          status = v == 'ALL' ? null : v;
          cursor = null;
          history.clear();
          page = null;
        });
        load();
      },
    ),
    if (page == null && !busy)
      OutlinedButton(onPressed: load, child: const Text('Reload records')),
    if (page case final result?) ...[
      if (result.rows.isEmpty)
        Padding(
          padding: const EdgeInsets.symmetric(vertical: 28),
          child: Semantics(
            container: true,
            liveRegion: true,
            child: Text(
              tool == OwnerTool.maintenance
                  ? 'No maintenance requests match this view.'
                  : 'No ${tool.label.toLowerCase()} match this view.',
            ),
          ),
        ),
      for (final row in result.rows)
        ListTile(
          contentPadding: EdgeInsets.zero,
          title: Text(row.title.isEmpty ? 'Listing ${row.id}' : row.title),
          subtitle: Text(
            [
              displayWords(row.status),
              switch (row) {
                LeaseAgreement a => displayWords(a.kind),
                OwnerTenancy t =>
                  '${t.start} · ${formatAmount(t.currency, t.rent)}',
                Inquiry i => displayWords(i.priority),
                Viewing v =>
                  '${MaterialLocalizations.of(context).formatMediumDate(v.start)} · ${TimeOfDay.fromDateTime(v.start).format(context)}',
                RentalApplication r => MaterialLocalizations.of(
                  context,
                ).formatMediumDate(r.created),
                OwnerListing l => displayWords(l.type),
                Stay b => '${b.guests} guests',
                MaintenanceTicket m => displayWords(m.priority),
              },
            ].join(' · '),
          ),
          trailing: const Icon(Icons.chevron_right),
          onTap: busy ? null : () => open(row),
        ),
      pager(history, cursor, result.next, (value) {
        setState(() {
          cursor = value;
          page = null;
        });
        load();
      }),
    ],
  ];
  List<Widget> draft() => [
    if (property == null) ...[
      const Text('Which property is this for?'),
      if (choices case final result?) ...[
        if (result.items.isEmpty)
          const Text('Add a property to your portfolio first.'),
        for (final record in result.items)
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(record.title),
            subtitle: Text(displayWords(record.status)),
            trailing: const Icon(Icons.chevron_right),
            onTap: () => setState(() => property = record),
          ),
        pager(properties, propertyCursor, result.cursor, (value) {
          propertyCursor = value;
          choose();
        }),
      ] else if (!busy)
        OutlinedButton(
          onPressed: choose,
          child: const Text('Retry property selection'),
        ),
    ] else ...[
      ListTile(
        contentPadding: EdgeInsets.zero,
        title: Text(property!.title),
        subtitle: const Text('Change property'),
        trailing: const Icon(Icons.swap_horiz),
        onTap: () => setState(() => property = null),
      ),
      if (tool == OwnerTool.agreements)
        agreementControls(null)
      else ...[
        if (listing)
          _Choice(
            label: 'Transaction type',
            choices: listingTypes,
            value: transaction,
            onChanged: (v) => setState(() => transaction = v),
          )
        else ...[
          _Choice(
            label: 'Priority',
            choices: maintenancePriorities,
            value: priority,
            onChanged: (v) => setState(() => priority = v),
          ),
          TextField(
            controller: category,
            maxLength: 40,
            decoration: const InputDecoration(
              labelText: 'Category',
              hintText: 'PLUMBING',
            ),
          ),
        ],
        _CopyFields(title, description, listing: listing),
        FilledButton(
          onPressed: busy ? null : create,
          child: Text(listing ? 'Save listing draft' : 'Submit repair request'),
        ),
      ],
    ],
  ];

  Widget agreementControls(LeaseAgreement? row) => _AgreementControls(
    key: ValueKey(
      [
        property?.id,
        row?.id,
        row?.version,
        row?.revision?.number,
        row?.status,
        row?.signatures,
      ].join('/'),
    ),
    row: row,
    property: row?.propertyId ?? property!.id,
    api: api,
    picking: widget.picking,
    cancel: (value) => setState(() => cancel = value),
    run: run,
    send: (action, body) async {
      final result = await run(
        (s) => api.changeAgreement(
          s,
          row,
          action,
          body,
          keyFor([row?.id, row?.version, action.name, body]),
        ),
      );
      if (result == null || !mounted) return;
      setState(() {
        detail = result;
        choosing = false;
        property = null;
        notice = 'Agreement saved · ${displayWords(result.status)}';
      });
    },
  );

  List<Widget> view(OperationRecord record) => [
    Text(record.title, style: Theme.of(context).textTheme.headlineSmall),
    Padding(
      padding: const EdgeInsets.symmetric(vertical: 12),
      child: Text(displayWords(record.status)),
    ),
    if (record case final OwnerListing l)
      _ListingControls(
        key: ValueKey([l.id, l.version, l.status].join('/')),
        record: l,
        picking: widget.picking,
        cancel: (v) => setState(() => cancel = v),
        api: api,
        run: run,
        updated: (result) {
          setState(() {
            detail = result;
            notice = 'Listing updated · ${displayWords(result.status)}';
          });
        },
        refresh: () => open(record),
      ),
    if (record case final Inquiry lead)
      _InquiryControls(
        key: ValueKey('${lead.id}/${lead.version}'),
        lead: lead,
        send: (action, input) async {
          final changed = await run(
            (s) => api.updateInquiry(
              s,
              lead,
              action,
              input,
              keyFor([lead.id, lead.version, action.name, input]),
            ),
          );
          if (!mounted || changed == null) return;
          setState(() {
            notice = action == LeadAction.note
                ? 'Follow-up saved.'
                : 'Enquiry updated · ${displayWords(changed.status)}';
            detail = changed;
          });
          await open(changed);
        },
        reload: () => open(lead),
      ),
    if (record is LeaseAgreement) agreementControls(record),
    if (record case final RentalApplication rental)
      _RentalControls(
        key: ValueKey([rental.id, rental.version, rental.status].join('/')),
        row: rental,
        review: (action, input) async {
          final changed = await run(
            (s) => api.reviewRental(
              s,
              rental,
              action,
              input,
              keyFor([rental.id, rental.version, action.name, input]),
            ),
          );
          if (!mounted || changed == null) return;
          setState(() {
            notice = 'Application updated · ${displayWords(changed.status)}';
            detail = changed;
          });
        },
        offer: (action, offer, input) async {
          final changed = await run(
            (s) => api.rentalOffer(
              s,
              rental,
              action,
              offer,
              input,
              keyFor([
                rental.id,
                offer?.id,
                offer?.version,
                action.name,
                input,
              ]),
            ),
          );
          if (!mounted || changed == null) return;
          setState(() {
            rental.offers.removeWhere((o) => o.id == changed.id);
            rental.offers.insert(0, changed);
            notice = 'Offer · ${displayWords(changed.status)}';
          });
        },
        save: (grant) async {
          final token = CancelToken();
          cancel = () => token.cancel();
          final file = await run(
            (s) => api.applicantDocument(s, rental, grant, token),
          );
          if (!mounted) return;
          setState(() => cancel = null);
          if (file == null || token.isCancelled) return;
          widget.picking(true);
          try {
            final path = await FilePicker.saveFile(
              fileName: file.name,
              bytes: file.bytes,
              mimeType: file.mime,
            );
            if (mounted) {
              setState(
                () => notice = path == null
                    ? 'Save cancelled.'
                    : 'Saved to your selected folder.',
              );
            }
          } catch (_) {
            if (mounted) {
              setState(
                () => notice =
                    'Could not save this document. Check storage access.',
              );
            }
          } finally {
            widget.picking(false);
          }
          if (mounted) await open(rental);
        },
      ),
    if (record case final Viewing visit)
      _ViewingControls(
        key: ValueKey('${visit.id}/${visit.version}'),
        row: visit,
        send: (action, input) async {
          final changed = await run(
            (s) => api.updateVisit(
              s,
              visit,
              action,
              input,
              keyFor([
                visit.id,
                visit.version,
                action.name,
                if (action != VisitAction.checkIn) input,
              ]),
            ),
          );
          if (!mounted || changed == null) return;
          setState(() {
            notice = 'Viewing updated · ${displayWords(changed.status)}';
            detail = changed;
          });
        },
        reload: () => open(visit),
      ),
    if (record case final OwnerTenancy lease) ...[
      metadata('Term', '${lease.start} – ${lease.end ?? "Open"}'),
      metadata(
        'Rent · ${displayWords(lease.frequency)}',
        formatAmount(lease.currency, lease.rent),
      ),
      metadata('Recurring fees', formatAmount(lease.currency, lease.fees)),
      if (lease.outstanding case final amount?)
        metadata(
          'Outstanding · ${lease.count} open',
          formatAmount(lease.currency, amount),
        ),
      _TenancyControls(
        key: ValueKey(lease.id),
        lease: lease,
        api: api,
        run: run,
        picking: widget.picking,
        cancel: (value) => setState(() => cancel = value),
        keyFor: keyFor,
        updated: (row) {
          setState(() {
            detail = row;
            dues = null;
            rentCursor = null;
            rentHistory.clear();
            request = null;
            notice = 'Tenancy updated · ${displayWords(row.status)}';
          });
        },
      ),
      OutlinedButton(
        onPressed: busy ? null : () => obligations(lease),
        child: const Text('View rent obligations'),
      ),
      if (dues case final result?) ...[
        if (result.rows.isEmpty)
          const Text('No obligations returned for this tenancy.'),
        for (final item in result.rows.take(shown))
          ExpansionTile(
            title: Text('${item.due} · ${displayWords(item.kind)}'),
            subtitle: Text(
              '${displayWords(item.status)} · ${formatAmount(item.currency, item.amount)}',
            ),
            expandedCrossAxisAlignment: CrossAxisAlignment.start,
            children: [
              metadata('Paid', formatAmount(item.currency, item.paid)),
              metadata('Refunded', formatAmount(item.currency, item.refunded)),
              metadata('Reference', item.id),
              _RentReview(
                key: ValueKey(item.id),
                api: api,
                lease: lease,
                item: item,
                run: run,
                keyFor: keyFor,
                reload: () async {
                  request = null;
                  await open(lease);
                  if (mounted) await obligations(lease);
                },
              ),
            ],
          ),
        if (shown < result.rows.length)
          TextButton(
            onPressed: () => setState(() => shown += 20),
            child: const Text("Show more obligations"),
          )
        else if (rentHistory.isNotEmpty || result.next != null)
          pager(rentHistory, rentCursor, result.next, (v) {
            setState(() {
              rentCursor = v;
              dues = null;
            });
            obligations(lease);
          }),
      ],
      metadata('Agreement', lease.agreement),
    ],
    if (record case final Stay stay) ...[
      metadata('Guests', stay.guests.toString()),
      metadata('Arrival', stay.arrival),
      metadata('Departure', stay.departure),
      if (stay.inAt.isNotEmpty) metadata('Checked in', stay.inAt),
      if (stay.outAt.isNotEmpty) metadata('Checked out', stay.outAt),
      metadata('Listing', stay.listing),
      _StayControls(
        key: ObjectKey(stay),
        row: stay,
        api: api,
        run: run,
        picking: widget.picking,
        cancel: (value) {
          if (mounted) setState(() => cancel = value);
        },
        reload: () => open(stay),
      ),
    ],
    if (record case final MaintenanceTicket ticket) ...[
      metadata('Category', displayWords(ticket.category)),
      metadata('Priority', displayWords(ticket.priority)),
      metadata('Responsibility', displayWords(ticket.responsibility)),
      metadata('Description', ticket.description),
      metadata('Reported', ticket.created),
      _RepairControls(
        key: ObjectKey(ticket),
        row: ticket,
        api: api,
        run: run,
        picking: widget.picking,
        cancel: (value) {
          if (mounted) setState(() => cancel = value);
        },
        saved: (result) {
          if (mounted) {
            setState(() {
              detail = result;
              notice = 'Maintenance record updated.';
            });
          }
        },
        reload: () => open(ticket),
      ),
    ],
    const Divider(),
    metadata('Property', record.propertyId),
    metadata('Record reference', record.id),
    OutlinedButton(
      onPressed: busy ? null : () => open(record),
      child: const Text('Reload details'),
    ),
  ];
  @override
  Widget build(BuildContext context) => RefreshIndicator(
    onRefresh: () async {
      if (busy || choosing) return;
      if (detail case final row?) {
        await open(row);
      } else {
        await load();
      }
    },
    child: ListView(
      key: ValueKey(
        detail?.id ?? property?.id ?? (choosing ? 'choose' : cursor ?? 'index'),
      ),
      padding: const EdgeInsets.fromLTRB(20, 12, 20, 36),
      physics: const AlwaysScrollableScrollPhysics(),
      children: [
        Text(tool.label, style: Theme.of(context).textTheme.displaySmall),
        Text(widget.session.current?.title ?? ''),
        const SizedBox(height: 16),
        if (detail != null || choosing)
          Align(
            alignment: Alignment.centerLeft,
            child: TextButton.icon(
              onPressed: busy ? null : reset,
              icon: const Icon(Icons.arrow_back),
              label: Text('All ${tool.label.toLowerCase()}'),
            ),
          ),
        // Keep the editor at the same sliver index across requests.
        Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            if (busy) const LinearProgressIndicator(),
            if (cancel != null)
              TextButton(
                onPressed: cancel,
                child: const Text("Cancel transfer"),
              ),
            if (notice != null)
              Semantics(liveRegion: true, child: Text(notice!)),
          ],
        ),
        IgnorePointer(
          ignoring: busy,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: choosing
                ? draft()
                : detail == null
                ? browse()
                : view(detail!),
          ),
        ),
      ],
    ),
  );
}
