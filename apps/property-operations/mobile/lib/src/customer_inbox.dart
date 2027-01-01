import 'dart:convert';
import 'package:dio/dio.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'package:intl/intl.dart';
import 'evidence_review.dart';
import 'gateway.dart';
import 'models.dart';
import 'portfolio_home.dart';
import 'session_controller.dart';
import 'security_proof.dart';

part 'customer_records.dart';
part 'stay_desk.dart';

class CustomerInbox extends StatefulWidget {
  const CustomerInbox({
    super.key,
    required this.workspace,
    required this.api,
    required this.session,
    required this.picking,
  });
  final Workspace workspace;
  final Gateway api;
  final SessionController session;
  final ValueChanged<bool> picking;
  @override
  State<CustomerInbox> createState() => _InboxState();
}

const _reasons = [
  'FACTUALLY_WRONG',
  'NOT_THIS_PLACE',
  'ABUSIVE',
  'PRIVATE_DATA',
  'FRAUDULENT',
];
String _when(String stamp) =>
    DateFormat.yMMMd().add_jm().format(DateTime.parse(stamp).toLocal());

class _InboxState extends State<CustomerInbox> {
  InboxAccess? access;
  InboxPage? page;
  InboxProperty? place;
  List<InboxRow>? records;
  InboxThread? thread;
  String? after, before, notice, error;
  final history = <String?>[];
  bool reviews = false, busy = false;
  final scroll = ScrollController();
  final text = TextEditingController();
  String? task, fingerprint, intent;
  InboxRow? target;
  String reason = _reasons.first, mode = 'VOICE';
  DateTime? start;
  bool confirmed = false;
  CancelToken? transfer;
  double? progress;
  final files = <String, ({String name, String? completion, String status})>{};
  Gateway get api => widget.api;
  bool get active => mounted && widget.session.current == widget.workspace;
  bool may(String code) => access?.permits(code, place?.source) ?? false;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (active) properties();
    });
  }

  @override
  void dispose() {
    transfer?.cancel();
    scroll.dispose();
    text.dispose();
    super.dispose();
  }

  void top() {
    if (scroll.hasClients) scroll.jumpTo(0);
  }

  void clear() {
    text.clear();
    files.clear();
    target = null;
    confirmed = false;
    task = null;
    intent = null;
    fingerprint = null;
    start = null;
    reason = _reasons.first;
    mode = 'VOICE';
    error = null;
    notice = null;
  }

  Future<void> run(Future<void> Function() work, {bool fresh = false}) async {
    if (busy || !active) return;
    setState(() {
      busy = true;
      notice = error = null;
    });
    try {
      if (fresh) {
        await widget.session.waitUntilIdle();
        if (!active) return;
        final member = widget.workspace.kind == WorkspaceKind.business
            ? await widget.session.canonicalRequest(
                (s) => api.myAuthority(s, widget.workspace),
              )
            : null;
        if (!active) return;
        access = InboxAccess(widget.workspace, member);
      }
      await work();
    } catch (_) {
      if (fresh && widget.workspace.kind == WorkspaceKind.business) {
        access = null;
        page = null;
        place = null;
        thread = null;
        records = null;
        clear();
      }
      error =
          'Unable to confirm this request. Check access and reload before trying again.';
    } finally {
      if (active) {
        setState(() {
          busy = false;
          transfer = null;
          progress = null;
        });
        if (error != null) top();
      }
    }
  }

  Future<T> scoped<T>(
    Future<T> Function(Session) action, {
    bool write = false,
  }) async {
    final result = await widget.session.scopedRequest(
      widget.workspace,
      action,
      write: write,
    );
    if (result == null || !active) throw Problem.denied;
    return result;
  }

  Future<void> properties([String? cursor]) => run(() async {
    clear();
    place = null;
    thread = null;
    records = null;
    page = null;
    if (!may('support:read') && !may('reviews:read') && !may('pms:read')) {
      error = 'This membership has no customer record access.';
      return;
    }
    page = await scoped((s) => api.inboxProperties(s, access!, after: cursor));
    after = cursor;
    top();
  }, fresh: true);
  Future<void> list(InboxProperty property, bool tab) => run(() async {
    clear();
    place = property;
    reviews = tab;
    records = null;
    thread = null;
    before = null;
    top();
    records = await scoped(
      (s) => api.customerRecords(s, access!, property.source, tab),
    );
  }, fresh: true);
  Future<void> open(String id, [String? cursor]) => run(() async {
    clear();
    thread = null;
    top();
    thread = await scoped(
      (s) => api.conversation(s, access!, place!.source, id, before: cursor),
    );
    before = cursor;
  }, fresh: true);
  void compose(String step, [InboxRow? row]) {
    setState(() {
      clear();
      task = step;
      target = row;
    });
    top();
  }

  Future<void> chooseTime() async {
    final now = DateTime.now();
    final day = await showDatePicker(
      context: context,
      firstDate: DateUtils.dateOnly(now),
      lastDate: DateTime(now.year, now.month + 3, now.day),
    );
    if (day == null || !mounted || !active) return;
    final hour = await showTimePicker(
      context: context,
      initialTime: TimeOfDay.now(),
    );
    if (hour != null && active) {
      setState(() {
        start = day.add(Duration(hours: hour.hour, minutes: hour.minute));
        confirmed = false;
      });
    }
  }

  Future<void> attach() => run(() async {
    final file = await pickProof(widget.picking, () => active);
    if (file == null || !active) return;
    final token = CancelToken();
    setState(() {
      transfer = token;
    });
    final id = await widget.session.canonicalRequest(
      (s) => api.uploadProof(
        s,
        'CONVERSATION',
        file,
        api.newRequestReference(),
        token,
        (n, total) {
          if (active && total > 0) setState(() => progress = n / total);
        },
        company: access!.member?.org,
      ),
    );
    if (!active) return;
    if (id == null || token.isCancelled) {
      error = 'Upload interrupted. Choose the file again.';
      return;
    }
    files[id] = (
      name: file.name,
      completion: api.newRequestReference(),
      status: 'UPLOADED',
    );
    await check(id);
  });
  Future<void> check(String id) async {
    final file = files[id]!;
    final result = await widget.session.canonicalRequest(
      (s) => api.checkMedia(
        s,
        id,
        completion: file.completion,
        company: access!.member?.org,
      ),
    );
    if (!active) return;
    if (result == null) {
      error = 'Check the upload again before sending.';
      return;
    }
    files[id] = (name: file.name, completion: null, status: result.status);
  }

  Future<void> saveFile(InboxRow message, int index, {WorksRequest? request}) =>
      run(() async {
        final token = CancelToken();
        setState(() {
          transfer = token;
        });
        final data = await scoped(
          (s) => request != null
              ? api.worksFile(s, widget.workspace, request, index, token)
              : api.customerFile(
                  s,
                  access!,
                  place!.source,
                  thread!.info['id'],
                  message['id'],
                  index,
                  before,
                  token,
                ),
        );
        if (!active || token.isCancelled) return;
        if (data.length < 5) throw Problem.contract;
        final ext = String.fromCharCodes(data.take(5)) == '%PDF-'
            ? 'pdf'
            : data[0] == 255 && data[1] == 216 && data[2] == 255
            ? 'jpg'
            : data[0] == 137 &&
                  String.fromCharCodes(data.skip(1).take(3)) == 'PNG'
            ? 'png'
            : null;
        if (ext == null) {
          error = 'Only PDF, JPEG and PNG attachments can be saved here.';
          return;
        }
        widget.picking(true);
        try {
          final path = await FilePicker.saveFile(
            fileName: 'Ownesto-message-${index + 1}.$ext',
            bytes: data,
            mimeType: ext == 'pdf'
                ? 'application/pdf'
                : ext == 'jpg'
                ? 'image/jpeg'
                : 'image/png',
          );
          notice = path == null
              ? 'Save cancelled.'
              : 'Saved to your selected location.';
        } finally {
          widget.picking(false);
        }
        top();
      });
  Future<void> send(String step, InboxRow data) => run(() async {
    final property = place!.source;
    final id = reviews ? target!['id'] : thread!.info['id'];
    final payload = jsonEncode([property, id, step, data]);
    if (payload != fingerprint) {
      intent = api.newRequestReference();
      fingerprint = payload;
    }
    if (reviews) {
      final updated = await scoped(
        (s) => api.answerReview(s, access!, property, id, data, intent!),
        write: true,
      );
      records = [
        for (final r in records!)
          if (r['id'] == id) updated else r,
      ];
    } else {
      thread = await scoped(
        (s) => api.updateConversation(
          s,
          access!,
          property,
          id,
          step,
          data,
          intent!,
        ),
        write: true,
      );
      before = null;
    }
    clear();
    notice = switch (step) {
      'messages' => 'Message sent.',
      'read' => 'Read marker saved.',
      'contact' =>
        data['contact'] == ''
            ? 'Contact withdrawn.'
            : 'Sharing preference saved.',
      'calls' => 'Call requested.',
      'answer' => 'Call updated.',
      _ =>
        data['action'] == 'RESPOND'
            ? 'Public reply posted.'
            : 'Challenge submitted for review.',
    };
    top();
  }, fresh: true);
  List<Widget> composer() {
    final step = task!, row = target;
    final review = step == 'RESPOND' || step == 'CHALLENGE';
    final action = ['AGREE', 'DECLINE', 'CANCEL'].contains(step);
    final withdrawal = step == 'withdraw';
    final label = switch (step) {
      'messages' => 'Send message',
      'calls' => 'Request call',
      'contact' => 'Share contact',
      'withdraw' => 'Withdraw contact',
      'RESPOND' => 'Post public reply',
      'CHALLENGE' => 'Submit challenge',
      _ => '${displayWords(step)} call',
    };
    final content = text.text.trim();
    final len = utf8.encode(content).length;
    final limit = review
        ? 2000
        : step == 'calls'
        ? 300
        : step == 'contact'
        ? 200
        : 4000;
    final valid =
        (action ||
            withdrawal ||
            len >=
                    (step == 'messages'
                        ? 1
                        : step == 'contact'
                        ? 5
                        : 3) &&
                len <= limit) &&
        (step == 'calls' ? start?.isAfter(DateTime.now()) == true : true) &&
        files.values.every((f) => f.status == 'READY') &&
        (step == 'messages' || confirmed);
    return [
      OutlinedButton(
        onPressed: busy ? null : () => composeBack(),
        child: const Text('Discard and go back'),
      ),
      Text(label, style: Theme.of(context).textTheme.titleLarge),
      Text(review ? row!['body'] : thread!.info['customer_name']),
      if (review)
        Text(
          step == 'RESPOND'
              ? 'This response is public. Omit phone numbers and emails. You can respond once.'
              : 'A low rating alone is insufficient. The review stays visible during moderation.',
        ),
      if (step == 'CHALLENGE')
        DropdownButtonFormField<String>(
          initialValue: reason,
          items: [
            for (final v in _reasons)
              DropdownMenuItem(value: v, child: Text(displayWords(v))),
          ],
          onChanged: busy
              ? null
              : (v) => setState(() {
                  reason = v!;
                  confirmed = false;
                }),
          decoration: const InputDecoration(labelText: 'Reason'),
        ),
      if (step == 'contact' || withdrawal)
        Text(
          withdrawal
              ? 'This stops future sharing. The customer may have saved previous details.'
              : 'Details become visible when both sides agree to share contact information.',
        ),
      if (action) Text('${row!["topic"]} · ${_when(row["starts_at"])}'),
      if (step == 'calls') ...[
        DropdownButtonFormField<String>(
          initialValue: mode,
          items: [
            for (final v in ['VOICE', 'VIDEO'])
              DropdownMenuItem(value: v, child: Text(displayWords(v))),
          ],
          onChanged: busy
              ? null
              : (v) => setState(() {
                  mode = v!;
                  confirmed = false;
                }),
          decoration: const InputDecoration(labelText: 'Call type'),
        ),
        OutlinedButton(
          onPressed: busy ? null : chooseTime,
          child: Text(
            start == null
                ? 'Choose local time'
                : _when(start!.toIso8601String()),
          ),
        ),
        const Text(
          'A request does not start a CF Meet call. Choose a future time within three months.',
        ),
      ],
      if (!action && !withdrawal)
        TextField(
          controller: text,
          enabled: !busy,
          maxLines: 4,
          minLines: 1,
          maxLength: limit,
          onChanged: (_) => setState(() => confirmed = false),
          decoration: InputDecoration(
            labelText: step == 'contact'
                ? 'Email or phone'
                : step == 'calls'
                ? 'Topic'
                : review
                ? 'Your explanation'
                : 'Message',
            errorText: len > limit ? 'Reduce to $limit UTF-8 bytes' : null,
          ),
        ),
      if (step == 'messages') ...[
        const Text(
          'Keep payment and contact information out of messages. Only attach files the customer may keep.',
        ),
        for (final entry in files.entries)
          ListTile(
            title: Text(entry.value.name),
            subtitle: Text(displayWords(entry.value.status)),
            trailing: IconButton(
              tooltip: 'Remove file',
              onPressed: busy
                  ? null
                  : () => setState(() => files.remove(entry.key)),
              icon: const Icon(Icons.close),
            ),
            onTap: busy || entry.value.status == 'READY'
                ? null
                : () => run(() => check(entry.key)),
          ),
        if (files.values.any((f) => f.status != 'READY'))
          const Text(
            'Tap a file to recheck its scan or remove rejected files.',
          ),
        if (files.length < 5)
          OutlinedButton(
            onPressed: busy ? null : attach,
            child: const Text('Attach PDF or image'),
          ),
      ] else
        CheckboxListTile(
          value: confirmed,
          title: Text('Confirm · $label'),
          onChanged: busy ? null : (v) => setState(() => confirmed = v == true),
        ),
      FilledButton(
        onPressed: busy || !valid
            ? null
            : () => send(
                review
                    ? 'review'
                    : action
                    ? 'answer'
                    : withdrawal
                    ? 'contact'
                    : step,
                review
                    ? {
                        'action': step,
                        'version': row!['version'],
                        'reason': step == 'CHALLENGE' ? reason : '',
                        'text': content,
                      }
                    : action
                    ? {
                        'call_id': row!['id'],
                        'version': row['version'],
                        'decision': step,
                      }
                    : step == 'messages'
                    ? {'text': content, 'files': files.keys.toList()}
                    : step == 'calls'
                    ? {
                        'mode': mode,
                        'starts_at': start!.toUtc().toIso8601String(),
                        'topic': content,
                      }
                    : {'contact': withdrawal ? '' : content},
              ),
        child: Text(label),
      ),
    ];
  }

  void composeBack() {
    setState(clear);
    top();
  }

  Widget reviewCard(InboxRow r) {
    final write = may('reviews:write');
    return Card(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          spacing: 10,
          children: [
            Text(
              '${r["overall"]} / 5 · ${displayWords(r["kind"])}',
              style: Theme.of(context).textTheme.titleLarge,
            ),
            Text('${displayWords(r["state"])} · ${_when(r["created_at"])}'),
            Text(r['body']),
            if (r['benefit'] != '') Text('Benefit disclosed · ${r["benefit"]}'),
            Wrap(
              spacing: 12,
              children: [
                for (final k in [
                  'accuracy',
                  'communication',
                  'cleanliness',
                  'maintenance',
                  'safety',
                  'value',
                  'service',
                ])
                  if (r[k] != null) Text('${displayWords(k)} ${r[k]}/5'),
              ],
            ),
            if (r['response'] != '') Text('Our response · ${r["response"]}'),
            if (r['challenge'] != '')
              Text('${displayWords(r["challenge"])} · ${r["challenge_note"]}'),
            if (r['decision_reason'] != '')
              Text('Decision · ${r["decision_reason"]}'),
            if (write &&
                r['response'] == '' &&
                ['PUBLISHED', 'CHALLENGED'].contains(r['state']))
              OutlinedButton(
                onPressed: busy ? null : () => compose('RESPOND', r),
                child: const Text('Reply publicly'),
              ),
            if (write && r['challenge'] == '' && r['state'] == 'PUBLISHED')
              TextButton(
                onPressed: busy ? null : () => compose('CHALLENGE', r),
                child: const Text('Challenge review'),
              ),
          ],
        ),
      ),
    );
  }

  List<Widget> conversation(InboxThread t) {
    final r = t.info,
        write = may('support:write'),
        allowed = write && r['open'] == true;
    final incoming = t.messages.where((m) => m['mine'] == false);
    return [
      OutlinedButton(
        onPressed: busy ? null : () => list(place!, false),
        child: const Text('Back to conversations'),
      ),
      Text(r['customer_name'], style: Theme.of(context).textTheme.titleLarge),
      Text('${r["title"]} · ${displayWords(r["kind"])}'),
      Text('Record · ${r["record_id"]}'),
      if (!r['open']) const Text('This conversation has closed.'),
      if (r['their_contact'] != null)
        SelectableText('Shared contact · ${r["their_contact"]}')
      else if (r['i_shared_contact'])
        const Text('Waiting for the customer to share contact details.')
      else if (r['they_shared_contact'])
        const Text('The customer agreed to exchange contact details.'),
      Wrap(
        spacing: 8,
        children: [
          if (allowed)
            FilledButton(
              onPressed: busy ? null : () => compose('messages'),
              child: const Text('Write message'),
            ),
          if (allowed && !r['i_shared_contact'])
            TextButton(
              onPressed: busy ? null : () => compose('contact'),
              child: const Text('Share contact'),
            ),
          if (write && r['i_shared_contact'])
            TextButton(
              onPressed: busy ? null : () => compose('withdraw'),
              child: const Text('Withdraw contact'),
            ),
          if (write && incoming.isNotEmpty && r['unread'] > 0)
            TextButton(
              onPressed: busy
                  ? null
                  : () => send('read', {'message_id': incoming.first['id']}),
              child: const Text('Mark read through this page'),
            ),
          if (allowed && !t.calls.any((c) => c['state'] == 'ASKED'))
            OutlinedButton(
              onPressed: busy ? null : () => compose('calls'),
              child: const Text('Request call'),
            ),
        ],
      ),
      for (final c in t.calls)
        ListTile(
          contentPadding: EdgeInsets.zero,
          title: Text('${c["topic"]} · ${displayWords(c["state"])}'),
          subtitle: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text('${displayWords(c["mode"])} · ${_when(c["starts_at"])}'),
              if (allowed &&
                  c['asked_by'] == 'CUSTOMER' &&
                  c['state'] == 'ASKED')
                Wrap(
                  children: [
                    if (DateTime.parse(c['starts_at']).isAfter(DateTime.now()))
                      TextButton(
                        onPressed: busy ? null : () => compose('AGREE', c),
                        child: const Text('Agree to call'),
                      ),
                    TextButton(
                      onPressed: busy ? null : () => compose('DECLINE', c),
                      child: const Text('Decline call'),
                    ),
                  ],
                ),
              if (allowed &&
                  (c['state'] == 'AGREED' ||
                      c['state'] == 'ASKED' && c['asked_by'] == 'HOLDER'))
                TextButton(
                  onPressed: busy ? null : () => compose('CANCEL', c),
                  child: const Text('Cancel call'),
                ),
            ],
          ),
        ),
      if (before != null)
        OutlinedButton(
          onPressed: busy ? null : () => open(r['id']),
          child: const Text('Latest messages'),
        ),
      if (t.next != null)
        OutlinedButton(
          onPressed: busy ? null : () => open(r['id'], t.next),
          child: const Text('Older messages'),
        ),
      for (final m in t.messages.reversed)
        Align(
          alignment: m['mine']
              ? AlignmentDirectional.centerEnd
              : AlignmentDirectional.centerStart,
          child: FractionallySizedBox(
            widthFactor: .91,
            child: Card(
              color: m['mine']
                  ? Theme.of(context).colorScheme.secondaryContainer
                  : null,
              child: Padding(
                padding: const EdgeInsets.all(14),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  spacing: 8,
                  children: [
                    Text(
                      '${m["mine"] ? "Our team" : r["customer_name"]} · ${_when(m["created_at"])}',
                      style: Theme.of(context).textTheme.labelMedium,
                    ),
                    Text(m['body']),
                    for (final warning in m['warnings'])
                      Text(
                        warning == 'PAYMENT_OUTSIDE'
                            ? 'Payment warning · Keep payments on platform.'
                            : warning == 'CONTACT_DETAILS'
                            ? 'Check contact sharing before responding.'
                            : displayWords(warning),
                      ),
                    for (int i = 0; i < m['files']; i++)
                      TextButton(
                        onPressed: busy ? null : () => saveFile(m, i),
                        child: Text('Save attachment ${i + 1}'),
                      ),
                  ],
                ),
              ),
            ),
          ),
        ),
    ];
  }

  bool works = false;
  List<WorksRequest>? requests;
  WorksRequest? selected;
  String? decision;
  String until = '';
  Future<void> worksList() => run(() async {
    clear();
    selected = null;
    decision = null;
    works = true;
    requests = null;
    top();
    requests = await scoped((s) => api.tenantWorks(s, widget.workspace));
  });
  void decide(WorksRequest? r, [String? choice]) {
    setState(() {
      clear();
      selected = r;
      decision = choice;
      until = '';
    });
    top();
  }

  Future<void> expiry() async {
    final now = DateTime.now().toUtc();
    final first = DateTime(now.year, now.month, now.day + 1);
    final day = await showDatePicker(
      context: context,
      firstDate: first,
      lastDate: DateTime(now.year + 5, now.month, now.day),
    );
    if (active && day != null) {
      setState(() {
        until = day.toIso8601String().substring(0, 10);
        confirmed = false;
      });
    }
  }

  Future<void> sendDecision(WorksRequest r, String choice) => run(() async {
    final payload = jsonEncode([r.id, r.version, choice, text.text, until]);
    if (fingerprint != payload) {
      intent = api.newRequestReference();
      fingerprint = payload;
    }
    final value = await scoped(
      (s) => api.decideWorks(
        s,
        widget.workspace,
        r,
        choice,
        text.text,
        until,
        intent!,
      ),
      write: true,
    );
    if (!active) return;
    requests = [
      for (final entry in requests!)
        if (entry.id == r.id) value else entry,
    ];
    decide(value);
    notice = 'Decision recorded · ${displayWords(value.state)}';
  });
  List<Widget> worksPanel() {
    final r = selected, choice = decision;
    final grant = choice == 'GRANT';
    final valid =
        utf8.encode(text.text.trim()).length <= 2000 &&
        (grant ? until.isNotEmpty : text.text.trim().length >= 3);
    return [
      OutlinedButton(
        onPressed: busy
            ? null
            : () {
                if (r != null) {
                  decide(null);
                } else {
                  setState(() {
                    works = false;
                    clear();
                  });
                  properties(after);
                }
              },
        child: Text(
          r == null ? 'Back to customer inbox' : 'All works requests',
        ),
      ),
      Text(
        'Tenant works requests',
        style: Theme.of(context).textTheme.titleLarge,
      ),
      if (r == null) ...[
        TextButton(
          onPressed: busy ? null : worksList,
          child: const Text('Refresh requests'),
        ),
        if (requests?.isEmpty == true)
          const Text('No tenant works requests in this workspace.'),
        if (requests?.length == 200)
          const Text('Showing up to 200 requests, pending first.'),
        for (final v in requests ?? <WorksRequest>[])
          ListTile(
            contentPadding: EdgeInsets.zero,
            title: Text(v.title),
            subtitle: Text(
              '${displayWords(v.state)} · ${_when(v.created.toIso8601String())}',
            ),
            trailing: const Icon(Icons.chevron_right),
            enabled: !busy,
            onTap: () => decide(v),
          ),
      ] else ...[
        Text(r.title, style: Theme.of(context).textTheme.titleMedium),
        Text(
          '${displayWords(r.state)} · ${_when(r.created.toIso8601String())}',
        ),
        Text(r.description),
        Text('Property · ${r.property}'),
        if (r.unit != null) Text('Unit · ${r.unit}'),
        Text('Tenancy · ${r.tenancy}'),
        if (r.until != null)
          Text(
            'Until · ${r.until!.toUtc().toIso8601String().substring(0, 10)} at 00:00 UTC',
          ),
        if (r.answered != null)
          Text('Answered · ${_when(r.answered!.toIso8601String())}'),
        if (r.conditions.isNotEmpty) Text(r.conditions),
        for (int i = 0; i < r.files; i++)
          OutlinedButton(
            onPressed: busy ? null : () => saveFile({}, i, request: r),
            child: Text('Save evidence ${i + 1}'),
          ),
        if (choice == null)
          Wrap(
            spacing: 8,
            children: [
              for (final option in r.decisions)
                OutlinedButton(
                  onPressed: busy ? null : () => decide(r, option),
                  child: Text('${displayWords(option)} permission'),
                ),
            ],
          )
        else ...[
          if (grant) ...[
            const Text(
              'Permission ends at 00:00 UTC on the selected date or when the tenancy ends, whichever comes first.',
            ),
            OutlinedButton(
              onPressed: busy ? null : expiry,
              child: Text(until.isEmpty ? 'Choose expiry date' : until),
            ),
          ],
          if (choice == 'REVOKE')
            const Text(
              'Revoking permission immediately stops contracts and payments that depend on it.',
            ),
          TextField(
            controller: text,
            enabled: !busy,
            maxLength: 2000,
            minLines: 1,
            maxLines: 5,
            onChanged: (_) => setState(() => confirmed = false),
            decoration: InputDecoration(
              labelText: grant
                  ? 'Conditions (optional)'
                  : 'Reason for decision',
            ),
          ),
          CheckboxListTile(
            value: confirmed,
            title: Text(
              'Confirm · ${displayWords(choice)} permission for these works',
            ),
            onChanged: busy
                ? null
                : (v) => setState(() => confirmed = v == true),
          ),
          FilledButton(
            onPressed: busy || !confirmed || !valid
                ? null
                : () => sendDecision(r, choice),
            child: const Text('Record works decision'),
          ),
          TextButton(
            onPressed: busy ? null : () => decide(r),
            child: const Text('Discard decision'),
          ),
        ],
      ],
    ];
  }

  InboxProperty? operating, guestPlace;
  void closeRecords() {
    setState(() => operating = guestPlace = null);
    properties(after);
  }

  @override
  Widget build(BuildContext context) {
    if (guestPlace != null) return _GuestDesk(this, guestPlace!);
    if (operating != null) return _CustomerRecords(this, operating!);
    final p = place;
    return ListView(
      controller: scroll,
      padding: const EdgeInsets.all(18),
      children:
          [
                Text(
                  'Customer inbox',
                  style: Theme.of(context).textTheme.headlineSmall,
                ),
                Text(widget.workspace.title),
                if (p != null)
                  Text(p.label, style: Theme.of(context).textTheme.titleMedium),
                const SizedBox(height: 12),
                if (busy) LinearProgressIndicator(value: progress),
                if (transfer != null)
                  TextButton(
                    onPressed: () => transfer?.cancel(),
                    child: const Text('Cancel transfer'),
                  ),
                if (error != null || notice != null)
                  Semantics(liveRegion: true, child: Text(error ?? notice!)),
                if (works)
                  ...worksPanel()
                else if (task != null)
                  ...composer()
                else if (p == null) ...[
                  if (widget.workspace.role == 'OWNER' ||
                      widget.workspace.role == 'REPRESENTATIVE')
                    OutlinedButton.icon(
                      onPressed: busy ? null : worksList,
                      icon: const Icon(Icons.construction_outlined),
                      label: const Text('Tenant works requests'),
                    ),
                  const Text('Choose a property to see its customer records.'),
                  OutlinedButton(
                    onPressed: busy ? null : () => properties(after),
                    child: const Text('Refresh properties'),
                  ),
                  if (page?.items.isEmpty == true)
                    const Text('No property references are available here.'),
                  for (final item in page?.items ?? <InboxProperty>[])
                    Builder(
                      builder: (context) {
                        final support = access!.permits(
                          'support:read',
                          item.source,
                        );
                        final enabled =
                            support ||
                            access!.permits('reviews:read', item.source);
                        final operations = access!.permits(
                          'pms:read',
                          item.source,
                        );
                        return Column(
                          crossAxisAlignment: CrossAxisAlignment.stretch,
                          children: [
                            ListTile(
                              title: Text(item.label),
                              subtitle: Text(
                                enabled || operations
                                    ? item.source
                                    : 'Customer access required',
                              ),
                              enabled: !busy && enabled,
                              trailing: enabled
                                  ? const Icon(Icons.chevron_right)
                                  : null,
                              onTap: () => list(item, !support),
                            ),
                            if (operations &&
                                widget.workspace.kind ==
                                    WorkspaceKind.business &&
                                item.canonical != null)
                              OutlinedButton.icon(
                                icon: const Icon(Icons.hotel_outlined),
                                label: Text('Guest requests for ${item.label}'),
                                onPressed: busy
                                    ? null
                                    : () => setState(() => guestPlace = item),
                              ),
                            if (operations)
                              OutlinedButton.icon(
                                icon: const Icon(Icons.key_outlined),
                                label: Text(
                                  'Customer records for ${item.label}',
                                ),
                                onPressed: busy
                                    ? null
                                    : () => setState(() => operating = item),
                              ),
                          ],
                        );
                      },
                    ),
                  if (history.isNotEmpty)
                    OutlinedButton(
                      onPressed: busy
                          ? null
                          : () => properties(history.removeLast()),
                      child: const Text('Previous properties'),
                    ),
                  if (page?.next != null)
                    OutlinedButton(
                      onPressed: busy
                          ? null
                          : () {
                              history.add(after);
                              properties(page!.next);
                            },
                      child: const Text('More properties'),
                    ),
                ] else if (thread != null)
                  ...conversation(thread!)
                else ...[
                  OutlinedButton(
                    onPressed: busy ? null : () => properties(after),
                    child: const Text('Change property'),
                  ),
                  Wrap(
                    spacing: 8,
                    children: [
                      if (may('support:read'))
                        ChoiceChip(
                          label: const Text('Conversations'),
                          selected: !reviews,
                          onSelected: busy ? null : (_) => list(p, false),
                        ),
                      if (may('reviews:read'))
                        ChoiceChip(
                          label: const Text('Reviews'),
                          selected: reviews,
                          onSelected: busy ? null : (_) => list(p, true),
                        ),
                    ],
                  ),
                  TextButton(
                    onPressed: busy ? null : () => list(p, reviews),
                    child: const Text('Refresh records'),
                  ),
                  if (records?.isEmpty == true)
                    Text(
                      reviews
                          ? 'No customer reviews for this property.'
                          : 'No conversations for this property.',
                    ),
                  if (records?.length == 200)
                    const Text('Only the latest 200 records are available.'),
                  for (final r in records ?? <InboxRow>[])
                    if (reviews)
                      reviewCard(r)
                    else
                      ListTile(
                        title: Text(r['customer_name']),
                        subtitle: Text(
                          '${r["title"]} · ${r["open"] ? "Open" : "Closed"}',
                        ),
                        trailing: r['unread'] > 0
                            ? Text('${r["unread"]} unread')
                            : const Icon(Icons.chevron_right),
                        enabled: !busy,
                        onTap: () => open(r['id']),
                      ),
                ],
              ]
              .map(
                (child) => Padding(
                  padding: const EdgeInsets.only(bottom: 10),
                  child: child,
                ),
              )
              .toList(),
    );
  }
}
