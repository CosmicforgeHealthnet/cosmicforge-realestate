import 'dart:convert';
import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import 'package:dio/dio.dart';
import 'package:file_picker/file_picker.dart';
import 'evidence_review.dart';
import 'registered_records.dart';
import 'gateway.dart';
import 'models.dart';
import 'session_controller.dart';
import 'security_proof.dart';

class Passports extends StatefulWidget {
  const Passports({
    super.key,
    required this.workspace,
    required this.api,
    required this.session,
    this.picking,
  });
  final ValueChanged<bool>? picking;
  final Workspace workspace;
  final Gateway api;
  final SessionController session;
  @override
  State<Passports> createState() => _PassportsState();
}

String _title(Object? v) {
  final s = (v ?? '').toString().replaceAll('_', ' ').toLowerCase();
  return s.isEmpty ? '' : s[0].toUpperCase() + s.substring(1);
}

String _date(Object? v) {
  final time = DateTime.tryParse('$v');
  return time == null ? '' : DateFormat.yMMMd().add_jm().format(time.toLocal());
}

List<InboxRow> _rows(dynamic value) =>
    value is List ? value.whereType<InboxRow>().toList() : [];

class _PassportsState extends State<Passports> {
  InboxAccess? access;
  InboxPage? page;
  InboxProperty? selected;
  PassportTab tab = PassportTab.records;
  InboxRow? data, target;
  DeliveredReport? report;
  String? error, message, after, command, intent, signature;
  final previous = <String?>[];
  final fields = <String, TextEditingController>{};
  String audience = 'OWNER', service = 'marketplace', use = 'RENT';
  DateTime? expiry;
  bool browsing = false;
  bool busy = false, consent = false, proof = false;
  final attached =
      <
        String,
        ({String name, String? completion, String status, bool ready})
      >{};
  CancelToken? transfer;
  double? progress;
  final scroll = ScrollController();
  Gateway get api => widget.api;
  SessionController get session => widget.session;
  bool get active => mounted && session.current == widget.workspace;
  PassportScope get scope => PassportScope(access!, selected!);
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active) load();
    });
  }

  @override
  void dispose() {
    transfer?.cancel();
    scroll.dispose();
    for (final c in fields.values) {
      c.dispose();
    }
    super.dispose();
  }

  void reset() {
    for (final c in fields.values) {
      c.clear();
    }
    attached.clear();
    proof = consent = false;
    command = intent = signature = error = message = null;
    target = null;
    report = null;
    audience = 'OWNER';
    service = 'marketplace';
    use = 'RENT';
    expiry = null;
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  Future<T> scoped<T>(
    Future<T> Function(Session) action, {
    bool write = false,
  }) async {
    final r = await session.scopedRequest(
      widget.workspace,
      action,
      write: write,
    );
    if (!active || r == null) throw session.problem ?? Problem.denied;
    return r;
  }

  Future<void> run(Future<void> Function() task) async {
    if (!active || busy) return;
    setState(() {
      busy = true;
      error = message = null;
    });
    try {
      await session.waitUntilIdle();
      if (!active) return;
      final member = widget.workspace.kind == WorkspaceKind.business
          ? await session.canonicalRequest(
              (s) => api.myAuthority(s, widget.workspace),
            )
          : null;
      if (!active) return;
      access = InboxAccess(widget.workspace, member);
      await task();
    } catch (e) {
      if (!active) return;
      if (e == Problem.denied || e == Problem.revoked) {
        reset();
        page = null;
        data = null;
        selected = null;
        access = null;
      }
      if (e == Problem.stepUp && command != null) proof = true;
      error = e is Problem
          ? e.message
          : 'Unable to check this passport. Reload before trying again.';
    } finally {
      if (active) {
        setState(() => busy = false);
        top();
      }
    }
  }

  Future<void> load([String? cursor]) => run(() async {
    reset();
    page = null;
    data = null;
    selected = null;
    final list = await scoped(
      (s) => api.passportPlaces(s, access!, after: cursor),
    );
    page = list;
    after = cursor;
  });
  Future<void> read(InboxProperty place, PassportTab next) => run(() async {
    reset();
    selected = place;
    tab = next;
    data = null;
    data = await scoped((s) => api.passportRead(s, scope, tab));
  });
  Future<void> open(InboxRow row) => run(() async {
    report = await scoped((s) => api.passportReport(s, scope, row));
  });
  void edit(String name, [InboxRow? row]) {
    setState(() {
      reset();
      command = name;
      target = row;
    });
    top();
  }

  Future<void> confirm(
    String method,
    String code,
    String? challenge,
  ) => run(() async {
    final result = await session.canonicalRequest(
      (s) => api.confirmAccountProof(s, method, code, challenge: challenge),
    );
    if (!active) return;
    if (result != true) {
      error =
          session.problem?.message ?? 'Check the code or request a new one.';
      return;
    }
    proof = false;
    message = 'Security confirmed. Check the details before submitting again.';
  });
  Future<void> attach() => run(() async {
    if (!scope.can(tab, write: true) || attached.length >= 20) {
      throw Problem.denied;
    }
    final file = await pickProof(widget.picking ?? (_) {}, () => active);
    if (!active || file == null) return;
    final cancel = CancelToken();
    setState(() {
      transfer = cancel;
      progress = 0;
    });
    try {
      final id = await session.canonicalRequest(
        (s) => api.uploadProof(
          s,
          'PASSPORT_EVIDENCE',
          file,
          api.newRequestReference(),
          cancel,
          (sent, total) {
            if (active && total > 0) setState(() => progress = sent / total);
          },
          company: access!.member?.org,
        ),
      );
      if (!active) return;
      if (cancel.isCancelled) {
        error = 'Upload cancelled. Choose a file to try again.';
        return;
      }
      if (id == null) throw session.problem ?? Problem.network;
      attached[id] = (
        name: file.name,
        completion: api.newRequestReference(),
        status: 'Uploaded',
        ready: false,
      );
      await checkFile(id);
    } finally {
      transfer = null;
      progress = null;
    }
  });
  Future<void> checkFile(String id) async {
    if (!scope.can(tab, write: true)) throw Problem.denied;
    final f = attached[id]!;
    final result = await session.canonicalRequest(
      (s) => api.checkMedia(
        s,
        id,
        completion: f.completion,
        company: access!.member?.org,
      ),
    );
    if (!active) return;
    if (result == null) throw session.problem ?? Problem.network;
    attached[id] = (
      name: f.name,
      completion: null,
      status: '${_title(result.status)} · Scan ${_title(result.scan)}',
      ready: result.status == 'READY' && result.scan == 'CLEAN',
    );
  }

  Future<void> submit() async {
    if (command == null ||
        !consent ||
        busy ||
        proof ||
        attached.values.any((v) => !v.ready)) {
      return;
    }
    final values = <String, dynamic>{
      for (final e in fields.entries)
        if (e.value.text.trim().isNotEmpty) e.key: e.value.text.trim(),
    };
    final files =
        (values.remove('files') as String? ?? '')
            .split(RegExp(r'[,\s]+'))
            .where((v) => v.isNotEmpty)
            .toList()
          ..addAll(attached.keys);
    if (command == 'share') {
      if (!uuidV7.hasMatch(values['grantee_id'] ?? '') ||
          (values['purpose'] ?? '').length < 5 ||
          expiry == null ||
          !expiry!.isAfter(DateTime.now()) ||
          expiry!.isAfter(DateTime.now().add(const Duration(days: 90)))) {
        setState(
          () => error =
              'Check the recipient reference, purpose and end time within 90 days.',
        );
        return;
      }
      values.addAll({
        'grantee_domain': service,
        'expires_at': expiry!.toUtc().toIso8601String(),
      });
    }
    if (command == 'review' || command == 'answer') {
      if (files.length > 20 ||
          files.toSet().length != files.length ||
          files.any((v) => !uuidV7.hasMatch(v)) ||
          command == 'review' && files.isEmpty) {
        setState(
          () => error =
              'Check the document references. Attach up to 20 different references.',
        );
        return;
      }
      values['evidence'] = files;
      if (command == 'review') values['intended_use'] = use;
      if (command == 'answer' && (values['answer'] ?? '').length < 10) {
        setState(
          () => error = 'Enter at least 10 characters for your response.',
        );
        return;
      }
    }
    if (command == 'ACCEPT') values['visibility'] = audience;
    if (['ACCEPT', 'REJECT', 'REVOKE'].contains(command) &&
        (values['reason'] ?? '').length < 5) {
      setState(() => error = 'Give a reason of at least five characters.');
      return;
    }
    final proposal = jsonEncode([command, target?['id'], values]);
    if (signature != proposal) {
      intent = api.newRequestReference();
      signature = proposal;
    }
    await run(() async {
      await scoped(
        (s) => api.passportCommand(
          s,
          scope,
          tab,
          command!,
          target,
          values,
          intent!,
        ),
        write: true,
      );
      reset();
      data = null;
      message = 'Change recorded. Review the refreshed record.';
      data = await scoped((s) => api.passportRead(s, scope, tab));
    });
  }

  Widget field(String name, String label, int max) => TextField(
    controller: fields.putIfAbsent(name, TextEditingController.new),
    enabled: !busy,
    maxLength: max,
    maxLines: max > 300 ? 3 : 1,
    autocorrect: false,
    enableSuggestions: false,
    decoration: InputDecoration(labelText: label),
  );
  Widget select(
    String label,
    List<String> allowed,
    String current,
    ValueChanged<String> change,
  ) => DropdownButtonFormField<String>(
    initialValue: current,
    decoration: InputDecoration(labelText: label),
    isExpanded: true,
    items: [
      for (final v in allowed)
        DropdownMenuItem(value: v, child: Text(_title(v))),
    ],
    onChanged: busy ? null : (v) => setState(() => change(v!)),
  );
  Widget heading(String text) =>
      Text(text, style: Theme.of(context).textTheme.titleLarge);
  Widget action(String name, VoidCallback onTap) =>
      OutlinedButton(onPressed: busy ? null : onTap, child: Text(name));
  List<Widget> form() {
    const allowed = ['OWNER', 'BUYER', 'PUBLIC'];
    final name = switch (command) {
      'share' => 'Share passport',
      'end' => 'End access',
      'review' => 'Request legal review',
      'answer' =>
        target?['can_appeal'] == true ? 'Appeal decision' : 'Answer case',
      _ => '${_title(command)} report',
    };
    return [
      heading(name),
      if (command == 'share') ...[
        const Text(
          'Verify the account and service. The recipient can open the buyer passport and reports shared with buyers until access ends.',
        ),
        select(
          'Recipient service',
          ['marketplace', 'professional-services', 'property-manager'],
          service,
          (v) => service = v,
        ),
        field('grantee_id', 'Recipient account reference', 36),
        field('purpose', 'Purpose of access', 300),
        action(
          expiry == null
              ? 'Choose end time within 90 days'
              : 'Ends · ${_date(expiry)}',
          () async {
            final now = DateTime.now();
            final day = await showDatePicker(
              context: context,
              firstDate: now,
              lastDate: now.add(const Duration(days: 90)),
              initialDate: now.add(const Duration(days: 1)),
            );
            if (day == null || !mounted) return;
            final time = await showTimePicker(
              context: context,
              initialTime: TimeOfDay.now(),
            );
            if (time != null && mounted) {
              setState(
                () => expiry = DateTime(
                  day.year,
                  day.month,
                  day.day,
                  time.hour,
                  time.minute,
                ),
              );
            }
          },
        ),
      ],
      if (command == 'end') ...[
        Text('${target!["grantee_domain"]} · ${target!["grantee_id"]}'),
        Text(target!['purpose']),
        const Text('This ends access immediately.'),
      ],
      if (command == 'review') ...[
        const Text(
          'Start a review or submit additional evidence requested by the reviewer.',
        ),
        select(
          'Intended use',
          ['RENT', 'SALE', 'SHORT_LET', 'LEASE', 'OFF_PLAN'],
          use,
          (v) => use = v,
        ),
        field('note', 'Note for reviewer', 2000),
      ],
      if (command == 'answer') ...[
        Text(target!['notice']),
        field('answer', 'Your response', 2000),
      ],
      if (command == 'review' || command == 'answer') ...[
        const Text(
          'Attach up to 20 PDF, JPEG or PNG files. Only documents with a clean scan can be used.',
        ),
        for (final entry in attached.entries) ...[
          Text('${entry.value.name} · ${entry.value.status}'),
          if (!entry.value.ready)
            action(
              entry.value.completion != null
                  ? 'Retry confirmation'
                  : 'Check document status',
              () => run(() => checkFile(entry.key)),
            ),
          action(
            'Remove document',
            () => setState(() => attached.remove(entry.key)),
          ),
        ],
        if (transfer != null) ...[
          LinearProgressIndicator(value: progress),
          TextButton(
            onPressed: () => transfer?.cancel(),
            child: const Text('Cancel upload'),
          ),
        ] else if (attached.length < 20)
          action('Attach document', attach),
        field('files', 'Evidence references, separated by commas', 820),
      ],
      if (['ACCEPT', 'REJECT', 'REVOKE'].contains(command)) ...[
        Text('${target!["title"]} · ${_title(target!["standing"])}'),
        if (command == 'ACCEPT') ...[
          const Text(
            'Acceptance can replace a previous revision. Buyers with access can read buyer reports. Public visibility also publishes a summary.',
          ),
          select(
            'Visibility',
            allowed.take(allowed.indexOf(target!['visibility']) + 1).toList(),
            audience,
            (v) => audience = v,
          ),
        ],
        field('reason', 'Reason for decision', 1000),
      ],
      CheckboxListTile(
        value: consent,
        onChanged: busy ? null : (v) => setState(() => consent = v!),
        title: const Text(
          'I have checked the property and confirm this action.',
        ),
      ),
      if (proof)
        SecurityProof(session: session, api: api, busy: busy, confirm: confirm),
      FilledButton(
        onPressed:
            busy || !consent || proof || attached.values.any((v) => !v.ready)
            ? null
            : submit,
        child: Text('Confirm ${name.toLowerCase()}'),
      ),
      action('Cancel', () {
        setState(reset);
        top();
      }),
    ];
  }

  List<Widget> records(InboxRow r) {
    final sections = r['sections'] as InboxRow;
    final legal = r['legal_review'];
    return [
      heading(
        sections['ownership_verified'] == true
            ? 'Ownership evidence verified'
            : 'Current ownership verification unavailable',
      ),
      Text(r['notice'] ?? 'A passport does not guarantee legal title.'),
      if (r['synced_at'] != null)
        Text('Professional records synced ${_date(r["synced_at"])}'),
      Text('Completed maintenance · ${sections["completed_maintenance"]}'),
      if (legal is InboxRow) ...[
        heading('Current legal review · ${_title(legal["intended_use"])}'),
        Text(
          'Valid until ${_date(legal["valid_until"])} · ${legal["limitations"]}',
        ),
        Text(legal['notice'] ?? ''),
      ],
      for (final name in [
        'ownership',
        'transfers',
        'parcels',
        'maintenance',
        'equipment',
        'insurance',
        'construction',
      ])
        if (_rows(sections[name]).isNotEmpty)
          ExpansionTile(
            title: Text(
              '${_title(name)} · ${_rows(sections[name]).length} shown',
            ),
            children: [
              for (final line in _rows(sections[name])) ...[
                ListTile(
                  title: SelectableText('${line["id"]}'),
                  subtitle: Text(
                    [
                      for (final key in [
                        'status',
                        'title',
                        'claim_type',
                        'verified_at',
                        'expires_at',
                        'case_type',
                        'completed_at',
                        'parcel_ref',
                        'title_type',
                        'zoning',
                        'category',
                        'accepted_at',
                        'asset_type',
                        'kind',
                        'state',
                        'ends_at',
                        'scope',
                        'project_id',
                      ])
                        if (line[key] != null)
                          '${_title(key)} · ${key.endsWith("_at") ? _date(line[key]) : line[key]}',
                    ].join('\n'),
                  ),
                ),
                if (name == 'construction') ...construction(line),
              ],
            ],
          ),
      heading('Professional records'),
      if (_rows(r['components']).isEmpty)
        const Text('No professional records have been synced.'),
      for (final e in _rows(r['components'])) entry(e),
    ];
  }

  List<Widget> construction(InboxRow project) {
    final units = _rows(project['units']);
    return [
      if (units.isNotEmpty)
        ExpansionTile(
          title: Text('Built units · ${units.length}'),
          children: [
            for (final u in units)
              ListTile(
                title: Text('${u["code"]} · ${u["name"]}'),
                subtitle: Text(
                  [
                    _title(u['kind']),
                    if (u['floor'] != null) 'Floor ${u["floor"]}',
                    if (u['bedrooms'] != null) '${u["bedrooms"]} bedrooms',
                    if (u['area_sqm'] != null) '${u["area_sqm"]} m²',
                    if (u['record_id'] != null) '${u["record_id"]}',
                  ].join(' · '),
                ),
              ),
          ],
        ),
      for (final v in _rows(project['warranties']))
        ExpansionTile(
          title: const Text('Workmanship warranty'),
          children: [
            if (v['warranty_id'] != null) SelectableText('${v["warranty_id"]}'),
            if (v['terms'] != null) Text('${v["terms"]}'),
            if (v['starts_at'] != null) Text('From ${_date(v["starts_at"])}'),
            if (v['ends_at'] != null) Text('Until ${_date(v["ends_at"])}'),
          ],
        ),
      for (final f in _rows(project['papers'])) ...[
        ListTile(
          title: Text('${f["title"]}'),
          subtitle: Text(
            '${_title(f["kind"])} · ${_title(f["standing"])} · ${_date(f["given_at"])}',
          ),
        ),
        if (scope.access.permits('pms:read', scope.place.source))
          action('Save ${f["title"]}', () => savePaper(project['id'], f['id']))
        else
          const Text(
            'Property management read access is required to open this document.',
          ),
      ],
    ];
  }

  Future<void> savePaper(String project, String file) => run(() async {
    final token = CancelToken();
    setState(() => transfer = token);
    try {
      final bytes = await scoped(
        (s) => api.passportPaper(s, scope, project, file, token),
      );
      if (!active || token.isCancelled) return;
      if (bytes.length < 5) throw Problem.contract;
      final ext = String.fromCharCodes(bytes.take(5)) == '%PDF-'
          ? 'pdf'
          : bytes[0] == 255 && bytes[1] == 216 && bytes[2] == 255
          ? 'jpg'
          : bytes[0] == 137 &&
                String.fromCharCodes(bytes.skip(1).take(3)) == 'PNG'
          ? 'png'
          : null;
      if (ext == null) {
        error = 'Only PDF, JPEG and PNG files can be saved here.';
        return;
      }
      widget.picking?.call(true);
      try {
        final path = await FilePicker.saveFile(
          fileName: 'Ownesto-paper-${file.substring(28)}.$ext',
          bytes: bytes,
          mimeType: ext == 'pdf'
              ? 'application/pdf'
              : ext == 'jpg'
              ? 'image/jpeg'
              : 'image/png',
        );
        message = path == null
            ? 'Save cancelled.'
            : 'Saved to your selected location.';
      } finally {
        widget.picking?.call(false);
      }
    } finally {
      transfer = null;
    }
  });

  Widget entry(InboxRow row) {
    final write = scope.can(tab, write: true);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      spacing: 10,
      children: [
        const Divider(),
        if (tab == PassportTab.offers || tab == PassportTab.records) ...[
          heading('${row["title"]} · Revision ${row["revision"]}'),
          Text(
            '${row["issuer"]} · ${_title(row["kind"])} · ${_title(row["state"])} · ${_title(row["standing"])}',
          ),
          Text('${row["public_summary"]}'),
          Text('${_title(row["visibility"])} visibility'),
          if (row['valid_until'] != null)
            Text('Valid until ${_date(row["valid_until"])}'),
          if (row['state'] == 'ACCEPTED')
            action('Read signed report', () => open(row)),
          if (write && row['state'] == 'ACCEPTED')
            action('Revoke acceptance', () => edit('REVOKE', row)),
          if (write && row['state'] == 'PROPOSED') ...[
            if ([
              'CURRENT',
              'BLOCKING',
              'INCONCLUSIVE',
            ].contains(row['standing']))
              action('Review acceptance', () => edit('ACCEPT', row)),
            action('Reject offer', () => edit('REJECT', row)),
          ],
        ],
        if (tab == PassportTab.grants) ...[
          heading(row['purpose']),
          SelectableText('${row["grantee_domain"]} · ${row["grantee_id"]}'),
          Text(
            row['ended_at'] == null
                ? 'Expires · ${_date(row["expires_at"])}'
                : '${_title(row["end_reason"])} · ${_date(row["ended_at"])}',
          ),
          if (write &&
              row['ended_at'] == null &&
              DateTime.parse(row['expires_at']).isAfter(DateTime.now()))
            action('End access', () => edit('end', row)),
        ],
        if (tab == PassportTab.reviews) ...[
          heading('${_title(row["intended_use"])} · ${_title(row["state"])}'),
          Text(_date(row['created_at'])),
          if (row['valid_until'] != null)
            Text('Valid until ${_date(row["valid_until"])}'),
          for (final key in ['reason', 'note', 'limitations'])
            if ((row[key] ?? '') != '') Text('${row[key]}'),
          for (final check in _rows(row['checks']))
            Text(
              '${_title(check["code"])} · ${_title(check["outcome"])} · ${_title(check["method"])}',
            ),
          for (final signal in _rows(row['signals']))
            Text(_title(signal['code'])),
          ExpansionTile(
            title: const Text('Evidence references'),
            children: [for (final f in row['evidence']) SelectableText('$f')],
          ),
        ],
        if (tab == PassportTab.cases) ...[
          heading('${_title(row["category"])} · ${_title(row["state"])}'),
          if (row['held'] == true) const Text('On hold'),
          Text(row['notice']),
          if ((row['answer'] ?? '') != '')
            Text('Your response · ${row["answer"]}'),
          if (write && (row['can_answer'] == true || row['can_appeal'] == true))
            action(
              row['can_appeal'] == true ? 'Appeal decision' : 'Answer case',
              () => edit('answer', row),
            ),
        ],
      ],
    );
  }

  List<Widget> paper(DeliveredReport r) => [
    action('Back to passport', () => setState(() => report = null)),
    if (!r.current)
      const Text(
        'This signed report could not be confirmed as current. Check its standing before relying on it.',
      )
    else ...[
      heading(r.content['title']),
      Text('${r.content["outcome"]} · ${_date(r.delivered)}'),
      Text(r.body['summary']),
      Text(r.body['methodology']),
      for (final f in r.findings) ...[
        heading('${f["title"]} · ${f["severity"]}'),
        Text('${f["detail"]}'),
        Text('${f["recommendation"]}'),
      ],
      Text(r.body['conclusion']),
      Text(r.body['limitations']),
      Text(r.body['reliance']),
      for (final s in r.signatures)
        Text('${_title(s["discipline"])} · ${_date(s["created_at"])}'),
    ],
  ];
  @override
  Widget build(BuildContext context) {
    final items = _rows(data?['items']);
    final places =
        page?.items
            .where(
              (p) =>
                  access != null &&
                  (access!.permits('property:read', p.source) ||
                      access!.permits('content:read', p.source)),
            )
            .toList() ??
        [];
    final place = selected;
    if (browsing && place != null) {
      return RegisteredRecords(
        api: api,
        scope: scope,
        session: session,
        close: () {
          setState(() => browsing = false);
          read(place, tab);
        },
      );
    }
    return RefreshIndicator(
      onRefresh: () async {
        if (busy || command != null || report != null) return;
        if (place == null) {
          await load(after);
        } else {
          await read(place, tab);
        }
      },
      child: ListView(
        controller: scroll,
        physics: const AlwaysScrollableScrollPhysics(),
        padding: const EdgeInsets.fromLTRB(20, 12, 20, 60),
        children:
            [
                  Text(
                    widget.workspace.title,
                    style: Theme.of(context).textTheme.labelLarge,
                  ),
                  heading(place?.label ?? 'Property passports'),
                  if (place != null)
                    SelectableText('Workspace reference · ${place.canonical}'),
                  if (busy) const LinearProgressIndicator(),
                  if (transfer != null && command == null)
                    TextButton(
                      onPressed: () => transfer?.cancel(),
                      child: const Text('Cancel download'),
                    ),
                  if (message != null)
                    Semantics(liveRegion: true, child: Text(message!)),
                  if (error != null)
                    Semantics(
                      liveRegion: true,
                      child: Text(
                        error!,
                        style: TextStyle(
                          color: Theme.of(context).colorScheme.error,
                        ),
                      ),
                    ),
                  if (command != null)
                    ...form()
                  else if (report != null)
                    ...paper(report!)
                  else if (place == null) ...[
                    const Text(
                      'Review property evidence and control access. A passport does not guarantee legal title.',
                    ),
                    action('Refresh properties', () => load(after)),
                    if (page != null && places.isEmpty)
                      const Text(
                        'No properties with passport access on this page.',
                      ),
                    for (final item in places)
                      ListTile(
                        leading: const Icon(Icons.menu_book_outlined),
                        title: Text(item.label),
                        subtitle: Text(
                          item.canonical == null
                              ? 'Register this verified property first.'
                              : item.source,
                        ),
                        trailing: item.canonical != null
                            ? const Icon(Icons.chevron_right)
                            : null,
                        onTap: item.canonical == null || busy
                            ? null
                            : () => read(
                                item,
                                access!.permits('property:read', item.source)
                                    ? PassportTab.records
                                    : PassportTab.reviews,
                              ),
                      ),
                    if (previous.isNotEmpty)
                      action(
                        'Previous properties',
                        () => load(previous.removeLast()),
                      ),
                    if (page?.next != null)
                      action('More properties', () {
                        previous.add(after);
                        load(page!.next);
                      }),
                  ] else ...[
                    action('All passports', () => load(after)),
                    Wrap(
                      spacing: 8,
                      children: [
                        for (final item in PassportTab.values)
                          if (scope.can(item))
                            ChoiceChip(
                              label: Text(item.title),
                              selected: tab == item,
                              onSelected: busy
                                  ? null
                                  : (_) => read(place, item),
                            ),
                      ],
                    ),
                    action('Refresh passport', () => read(place, tab)),
                    if (widget.workspace.kind == WorkspaceKind.individual &&
                        scope.can(PassportTab.records))
                      OutlinedButton(
                        onPressed: busy
                            ? null
                            : () => setState(() => browsing = true),
                        child: const Text('Registered property records'),
                      ),
                    if (data != null && !busy) ...[
                      if (tab == PassportTab.records)
                        ...records(data!)
                      else ...[
                        if (tab == PassportTab.grants &&
                            scope.can(tab, write: true))
                          action('Share passport', () => edit('share')),
                        if (tab == PassportTab.reviews &&
                            scope.can(tab, write: true))
                          action(
                            'Request or update review',
                            () => edit('review'),
                          ),
                        if (items.isEmpty)
                          Text('No ${tab.title.toLowerCase()} to display.'),
                        for (final r in items) entry(r),
                        if (items.length ==
                            (tab.permission == 'content' ? 50 : 200))
                          const Text('Only recent records are available here.'),
                      ],
                    ],
                  ],
                ]
                .map<Widget>(
                  (child) => Padding(
                    padding: const EdgeInsets.only(bottom: 12),
                    child: child,
                  ),
                )
                .toList(),
      ),
    );
  }
}
