part of 'supply.dart';

const _topics = [
  'QUALITY',
  'DELIVERY',
  'PAYMENT',
  'WARRANTY',
  'FRAUD',
  'REVIEW',
  'PRIVACY',
  'CONTRACT',
  'UNSAFE_WORK',
  'WORKMANSHIP',
  'ABUSE',
  'COUNTERFEIT',
];
const _ratings = [
  'quality',
  'cost_accuracy',
  'punctuality',
  'communication',
  'safety',
  'warranty',
  'response',
  'cleanliness',
  'workmanship',
];

extension _VisitScreen on _SupplyState {
  SupplierVisit get target => SupplierVisit(site, order!);
  void hidePrivate() {
    hide?.cancel();
    transfer?.cancel();
    transfer = null;
    code = null;
    bytes = null;
  }

  Future<void> checkVisit({bool history = false}) => run(() async {
    clear();
    final r = await account(
      (s) => api.supplierVisit(s, target, feedback: history),
    );
    if (history) {
      feedback = r;
    } else {
      visit = r;
      feedback = null;
    }
  });
  Future<void> photo(String phase, int index) => run(() async {
    hidePrivate();
    final token = CancelToken();
    transfer = token;
    final data = await account(
      (s) => api.supplierPhoto(s, target, visit!, phase, index, token),
    );
    if (token.isCancelled ||
        !active ||
        WidgetsBinding.instance.lifecycleState != AppLifecycleState.resumed) {
      return;
    }
    bytes = data;
    hide = Timer(const Duration(minutes: 1), () {
      if (active) update(hidePrivate);
    });
  });
  void chooseVisit(VisitTask next, [String? id]) {
    update(() {
      clear();
      task = next;
      parent = id;
      signature = intent = null;
    });
  }

  Future<void> decideVisit() => run(() async {
    final type = task, current = visit;
    if (type == null || current == null || !consent || proof) return;
    final body = <String, dynamic>{};
    if (type == VisitTask.entry) {
      final rng = Random.secure();
      secret ??= List.generate(
        8,
        (_) => rng.nextInt(256).toRadixString(16).padLeft(2, '0'),
      ).join();
      body['code'] = secret;
      final directions = v('directions'), role = v('contact');
      if (role.isNotEmpty || directions.isNotEmpty) {
        if (role.isEmpty ||
            utf8.encode(directions).length > 220 ||
            !RegExp(r"^[\p{L}0-9 ,'-]+$", unicode: true).hasMatch(directions) ||
            RegExp(r'\d').allMatches(directions).length > 3 ||
            RegExp(r'\p{L}', unicode: true).allMatches(directions).length < 3) {
          throw Problem.invalid;
        }
        body.addAll({'entry_directions': directions, 'contact_role': role});
      }
    } else if (type != VisitTask.revoke) {
      final detail = v('detail');
      if (detail.length < (type == VisitTask.appeal ? 10 : 3) ||
          utf8.encode(detail).length > 1500) {
        throw Problem.invalid;
      }
      body['detail'] = detail;
      if (type == VisitTask.appeal) body['parent_id'] = parent;
      if (type == VisitTask.complaint) {
        if (v('reason').isEmpty) throw Problem.invalid;
        body['reason'] = v('reason');
      }
      if (type == VisitTask.review) {
        body['dimensions'] = {
          for (final k in _ratings)
            if (k == 'quality' || v(k).isNotEmpty) k: number(k, high: 5),
        };
        body['independent'] = true;
      }
    }
    final sig = jsonEncode([
      target.booking,
      current['version'],
      type.action,
      {...body}..remove('code'),
    ]);
    if (signature != sig) {
      signature = sig;
      intent = api.newIntent();
    }
    try {
      final result = await account(
        (s) => api.supplierVisit(
          s,
          target,
          task: type,
          before: current,
          body: body,
          intent: intent,
        ),
      );
      final issued = secret;
      clear();
      signature = intent = null;
      if (type.feedback) {
        feedback = result;
        message = 'Submission received. Refresh feedback to see all decisions.';
      } else {
        visit = feedback = null;
        message =
            '${_words(result["state"])} · Decision recorded. Refresh to check the latest visit.';
        if (type == VisitTask.entry &&
            WidgetsBinding.instance.lifecycleState ==
                AppLifecycleState.resumed) {
          code = issued;
          hide = Timer(const Duration(minutes: 1), () {
            if (active) update(hidePrivate);
          });
        }
      }
    } catch (e) {
      if (e == Problem.conflict) {
        clear();
        visit = feedback = null;
      }
      if (type == VisitTask.entry && e != Problem.stepUp) {
        clear();
        visit = null;
        message =
            'Check the visit and revoke any existing code before issuing another.';
      }
      rethrow;
    }
  });
  Widget taskButton(VisitTask t, [String? id]) =>
      button(t.label, () => chooseVisit(t, id));
  List<Widget> visitView() {
    final r = visit, h = feedback, t = task;
    return [
      title('Artisan appointment'),
      Text(order!['terms']['scope'] ?? 'Service visit'),
      SelectableText('Booking · ${order!["provider"]["booking_id"]}'),
      button('Back to order', () {
        visiting = false;
        clear();
        visit = feedback = null;
        read(order!['id']);
      }),
      if (!site.write)
        const Text('Your current permissions do not include visit management.')
      else ...[
        button('Refresh visit', () => checkVisit()),
        if (code != null) ...[
          title('One-time entry code'),
          SelectableText(code!),
          const Text(
            'Give this to the assigned artisan only. Hidden after one minute. Expires within ten minutes or at the end of the visit.',
          ),
          button('Hide code', () => update(hidePrivate)),
        ],
        if (r != null) ...[
          title(_words(r['state'])),
          Text('${_when(r["starts_at"])} – ${_when(r["ends_at"])}'),
          if (r['delay'] != null)
            Text(
              '${r["delay"]["reason"]} · Expected ${_when(r["delay"]["estimated_arrival"])}',
            ),
          if (r['report_detail'] != null) ...[
            title('Work report'),
            Text(r['report_detail']),
          ],
          if (r['report_digest'] != null)
            for (final phase in ['BEFORE', 'AFTER'])
              for (
                var k = 0;
                k < r[phase == 'BEFORE' ? 'before_count' : 'after_count'];
                k++
              )
                button(
                  '${_words(phase)} photo ${k + 1}',
                  () => photo(phase, k),
                ),
          if (bytes != null) ...[
            Image.memory(
              bytes!,
              semanticLabel: 'Private visit evidence',
              cacheWidth: 1000,
              errorBuilder: (_, _, _) => const Text(
                'Photo could not be displayed. Request a new copy.',
              ),
            ),
            button('Hide photo', () => update(hidePrivate)),
          ],
          if (t == null) ...[
            for (final step in VisitTask.values)
              if (step != VisitTask.appeal && target.allowed(r, step))
                taskButton(step),
            if (!target.approve && r['state'] == 'SUBMITTED')
              const Text(
                'Work decisions require maintenance approval permission.',
              ),
            button('Check feedback', () => checkVisit(history: true)),
          ],
          if (h != null) ...[
            title('Feedback and complaints'),
            if (h['items'].isEmpty)
              const Text('No submissions for this booking.'),
            for (final item in h['items']) ...[
              Text(
                '${_words(item["kind"])} · ${_words(item["state"])} · ${_when(item["created_at"])}',
              ),
              if (item['reason'] != null) Text(_words(item['reason'])),
              if (item['admin_case_id'] != null)
                SelectableText('Case · ${item["admin_case_id"]}'),
              if (t == null &&
                  [
                    'COMPLAINT:CLEARED',
                    'REVIEW:REMOVE',
                    'RESPONSE:KEEP',
                  ].contains('${item["kind"]}:${item["state"]}') &&
                  !h['items'].any(
                    (c) =>
                        c['kind'] == 'APPEAL' && c['parent_id'] == item['id'],
                  ))
                taskButton(VisitTask.appeal, item['id']),
            ],
          ],
          if (t != null) ...[
            title(t.label),
            if (t == VisitTask.entry) ...[
              const Text(
                'A new entry code replaces any unused code. Issue only when the assigned artisan is arriving.',
              ),
              select('contact', 'On-site contact', {
                '': 'No instructions',
                for (final k in [
                  'FRONT_DESK',
                  'SITE_OFFICE',
                  'SECURITY_POST',
                  'DUTY_MANAGER',
                ])
                  k: _words(k),
              }),
              field('directions', 'On-site directions (optional)', max: 220),
              const Text(
                'No private codes, links, direct handles or phone numbers.',
              ),
            ],
            if (t == VisitTask.revoke)
              const Text('Invalidate any unused code for this visit.'),
            if (t == VisitTask.accept)
              const Text(
                'Confirm only the work in this report. Payment requires separate authorisation.',
              ),
            if (t == VisitTask.complaint) ...[
              select('reason', 'Complaint reason', {
                '': 'Choose a reason',
                for (final k in _topics) k: _words(k),
              }),
              const Text('Attached photos may be shared as evidence.'),
            ],
            if (t == VisitTask.review)
              for (final k in _ratings)
                select(k, _words(k) + (k == 'quality' ? ' (required)' : ''), {
                  '': 'Choose rating',
                  for (int i = 1; i <= 5; i++) i.toString(): '$i of 5',
                }),
            if (t != VisitTask.entry && t != VisitTask.revoke)
              field('detail', 'Visit details or reason', max: 1500),
            CheckboxListTile(
              value: consent,
              onChanged: busy
                  ? null
                  : (v) => update(() => consent = v ?? false),
              title: Text(
                t == VisitTask.review
                    ? 'I confirm this is my independent review.'
                    : 'I have checked this booking and decision.',
              ),
            ),
            FilledButton(
              onPressed: busy || !consent || proof ? null : decideVisit,
              child: Text('Confirm ${t.label.toLowerCase()}'),
            ),
            button('Cancel decision', () => update(clear)),
          ],
        ],
      ],
    ];
  }
}
