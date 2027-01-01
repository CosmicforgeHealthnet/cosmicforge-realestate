import 'dart:convert';
import 'package:dio/dio.dart';
import 'package:file_picker/file_picker.dart';
import 'package:flutter/material.dart';
import 'evidence_review.dart' show pickProof;
import 'gateway.dart';
import 'company_rules.dart';
import 'security_proof.dart';
import 'models.dart';
import 'portfolio_home.dart';
import 'professional_guide.dart';
import 'session_controller.dart';

part 'quote_review.dart';
part 'mandates.dart';
part 'mandate_register.dart';
part 'professional_invoices.dart';
part 'company_charge.dart';
part 'delivered_reports.dart';
part 'report_consents.dart';
part 'room_documents.dart';
part 'file_handover.dart';
part 'service_feedback.dart';
part 'practice_schedule.dart';
part 'property_advice.dart';
part 'company_advice.dart';

class ProfessionalServices extends StatefulWidget {
  const ProfessionalServices({
    super.key,
    this.guide,
    this.picking,
    required this.session,
    required this.api,
    required this.workspace,
  });
  final ValueChanged<bool>? picking;
  final WorkspaceGuide? guide;
  final Workspace workspace;
  final SessionController session;
  final Gateway api;
  @override
  State<ProfessionalServices> createState() => _ProfessionalServicesState();
}

class _ProfessionalServicesState extends State<ProfessionalServices>
    implements GuideOwner {
  @override
  late final TaskGuide tour = TaskGuide(widget.guide);
  final name = TextEditingController(),
      purpose = TextEditingController(),
      scope = TextEditingController(),
      filter = TextEditingController();
  final history = <String?>[];
  bool busy = false, requests = false, form = false;
  String? notice, region, cursor, reference, last;
  Offering? offering;
  OwnerPage<ProfessionalItem>? directory;
  OwnerPage<PropertySummary>? properties;
  PropertySummary? property;
  bool? showTimeline;
  bool advice = false;
  bool get personalOwner =>
      workspace.kind == WorkspaceKind.individual && workspace.role == 'OWNER';
  bool consents = false, cases = false, reports = false, mandates = false;
  QuoteRequest? receipt, review;
  Gateway get api => widget.api;
  Workspace get workspace => widget.workspace;
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) load();
    });
  }

  @override
  void dispose() {
    tour.dispose();
    for (final c in [name, purpose, scope, filter]) {
      c.dispose();
    }
    super.dispose();
  }

  Future<T?> run<T>(
    Future<T> Function(Session) action, {
    bool write = false,
  }) async {
    if (busy || !mounted) return null;
    setState(() {
      busy = true;
      notice = null;
    });
    await widget.session.waitUntilIdle();
    if (!mounted) return null;
    final value = await widget.session.scopedRequest(
      workspace,
      action,
      write: write,
    );
    if (!mounted) return null;
    setState(() => busy = false);
    return value;
  }

  Future<void> load() async {
    final search = filter.text.trim().toUpperCase();
    if (!requests &&
        search.isNotEmpty &&
        !RegExp(r'^[A-Z]{2}(-[A-Z0-9]{1,3})?$').hasMatch(search)) {
      setState(() => notice = 'Enter a jurisdiction such as NG or NG-LA.');
      return;
    }
    setState(() {
      directory = null;
    });
    final result = await run(
      (s) => api.professionalPage(
        s,
        workspace,
        requests: requests,
        region: search.isEmpty ? null : search,
        cursor: cursor,
      ),
    );
    if (result != null) {
      setState(() => directory = result);
    }
  }

  void reset(bool target) {
    setState(() {
      form = false;
      requests = target;
      cursor = null;
      history.clear();
      offering = null;
      properties = null;
      property = null;
      region = null;
      receipt = null;
      review = null;
      name.clear();
      scope.clear();
      purpose.clear();
    });
    load();
  }

  Future<void> showOffering(Offering item) async {
    final result = await run((s) => api.offering(s, workspace, item));
    if (result != null) {
      setState(() {
        offering = result;
        region = result.regions.firstOrNull;
      });
    }
  }

  Future<void> choose(String? after) async {
    setState(() {
      form = true;
      property = null;
      properties = null;
    });
    final result = await run((s) => api.mappedProperties(s, workspace, after));
    if (result != null) {
      setState(() => properties = result);
    }
  }

  Future<void> send() async {
    final location = property, service = offering, area = region;
    final person = name.text.trim(),
        goal = purpose.text.trim(),
        description = scope.text.trim();
    if (location == null ||
        service == null ||
        area == null ||
        person.length < 2 ||
        goal.length < 5 ||
        description.length < 10) {
      setState(
        () => notice =
            'Select a property and jurisdiction. Enter your name, a purpose of at least five characters and a scope of at least ten.',
      );
      return;
    }
    final key = jsonEncode([
      workspace.id,
      service.id,
      location.id,
      area,
      person,
      goal,
      description,
    ]);
    if (last != key) {
      last = key;
      reference = api.newRequestReference();
    }
    final result = await run(
      (s) => api.requestQuote(
        s,
        workspace,
        service,
        location,
        area,
        person,
        goal,
        description,
        reference!,
      ),
      write: true,
    );
    if (result != null) {
      setState(() {
        receipt = result;
        form = false;
        reference = null;
        last = null;
      });
      if (tour.live && tour.route == GuidePath.request) {
        tour.change(GuideMode.complete);
      }
    }
  }

  Widget request(QuoteRequest item) => Card(
    child: ExpansionTile(
      title: Text(item.purpose),
      subtitle: Text(
        '${displayWords(item.state)} · ${item.region} · ${item.currency}',
      ),
      childrenPadding: const EdgeInsets.all(14),
      expandedCrossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(displayWords(item.service)),
        Text(item.scope),
        SelectableText(item.id),
        OutlinedButton(
          onPressed: () => setState(() => review = item),
          child: const Text('Review request'),
        ),
      ],
    ),
  );
  Widget mark(bool eligible, String name, Widget child) =>
      eligible ? GuideSpot(name, child) : child;
  List<Widget> browse() => [
    mark(
      !requests,
      'requests',
      OutlinedButton(
        onPressed: () => reset(!requests),
        child: Text(requests ? 'Find professionals' : 'My quote requests'),
      ),
    ),
    GuideSpot(
      'mandates',
      OutlinedButton(
        onPressed: () => setState(() => mandates = true),
        child: const Text('Mandates'),
      ),
    ),
    OutlinedButton(
      onPressed: () => setState(() => showTimeline = false),
      child: const Text('Professional appointments'),
    ),
    OutlinedButton(
      onPressed: () => setState(() => showTimeline = true),
      child: const Text('Work timeline'),
    ),
    OutlinedButton(
      onPressed: () => setState(() => cases = true),
      child: const Text('My complaints'),
    ),
    OutlinedButton(
      onPressed: () => setState(() => consents = true),
      child: const Text('Report consent'),
    ),
    OutlinedButton(
      onPressed: () => setState(() => reports = true),
      child: const Text('Delivered reports'),
    ),
    if (workspace.kind == WorkspaceKind.business)
      OutlinedButton(
        onPressed: () => setState(() => advice = true),
        child: const Text('Company advice and diligence'),
      ),
    if (personalOwner)
      OutlinedButton(
        onPressed: () => setState(() => advice = true),
        child: const Text('Property and sale advice'),
      ),
    if (!requests) ...[
      TextField(
        controller: filter,
        decoration: const InputDecoration(
          labelText: 'Jurisdiction',
          hintText: 'NG or NG-LA',
        ),
        textCapitalization: TextCapitalization.characters,
        onSubmitted: (_) => reset(false),
      ),
      TextButton(
        onPressed: () => reset(false),
        child: const Text('Search services'),
      ),
    ],
    if (directory case final page?) ...[
      if (page.rows.isEmpty)
        Semantics(
          container: true,
          liveRegion: true,
          child: const Text(
            'No matching records were returned for this workspace.',
          ),
        ),
      for (final row in page.rows)
        if (row is Offering)
          mark(
            page.rows.first == row,
            'service',
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(row.title),
              subtitle: Text('${row.name} · ${row.regions.join(", ")}'),
              trailing: const Icon(Icons.chevron_right),
              onTap: () => showOffering(row),
            ),
          )
        else if (row is QuoteRequest)
          mark(page.rows.first == row, 'request-item', request(row)),
      Row(
        mainAxisAlignment: MainAxisAlignment.spaceBetween,
        children: [
          TextButton(
            onPressed: history.isEmpty
                ? null
                : () {
                    cursor = history.removeLast();
                    load();
                  },
            child: const Text('Previous'),
          ),
          TextButton(
            onPressed: page.next == null || history.contains(page.next)
                ? null
                : () {
                    history.add(cursor);
                    cursor = page.next;
                    load();
                  },
            child: const Text('Next'),
          ),
        ],
      ),
    ] else if (!busy)
      TextButton(onPressed: load, child: const Text('Try again')),
  ];
  List<Widget> details(Offering item) => [
    TextButton(
      onPressed: () => reset(false),
      child: const Text('Back to directory'),
    ),
    Text(item.title, style: Theme.of(context).textTheme.headlineSmall),
    Text(item.name),
    if (item.verified) const Text('Firm verified'),
    Text(item.description),
    Text(item.modes.map(displayWords).join(' · ')),
    for (final p in item.people)
      ListTile(
        contentPadding: EdgeInsets.zero,
        title: Text(p.name),
        subtitle: Text(
          '${displayWords(p.profession)} · ${p.issuer} · ${p.region} · Credential expires ${p.expiry.toIso8601String().split("T").first}',
        ),
      ),
    if (!form &&
        workspace.kind == WorkspaceKind.business &&
        item.people.isNotEmpty &&
        item.accepting)
      OutlinedButton(
        onPressed: () => setState(() => advice = true),
        child: const Text('Request company appointment'),
      ),
    if (!form && personalOwner && item.people.isNotEmpty && item.accepting)
      OutlinedButton(
        onPressed: () => setState(() => advice = true),
        child: const Text('Request property or sale advice'),
      ),
    if (item.notice.isNotEmpty) Text(item.notice),
    if (!item.accepting || item.regions.isEmpty)
      const Text('This service is currently unavailable for quote requests.')
    else if (!form)
      GuideSpot(
        'brief',
        FilledButton(
          onPressed: () => choose(null),
          child: const Text('Request a quote'),
        ),
      )
    else ...[
      const Divider(height: 32),
      Text(
        'Request a quote in ${workspace.title}',
        style: Theme.of(context).textTheme.titleLarge,
      ),
      const Text('A confidential request in NGN. No payment is authorised.'),
      if (properties case final page?) ...[
        if (page.rows.isEmpty)
          const Text(
            'Register a property in this workspace before requesting a quote.',
          ),
        for (final record in page.rows)
          mark(
            (property ?? page.rows.first) == record,
            'send',
            ListTile(
              contentPadding: EdgeInsets.zero,
              title: Text(record.id),
              subtitle: Text(displayWords(record.status)),
              selected: property == record,
              leading: Icon(
                property == record
                    ? Icons.radio_button_checked
                    : Icons.radio_button_unchecked,
              ),
              onTap: () => setState(() => property = record),
            ),
          ),
        Wrap(
          children: [
            if (page.next != null)
              TextButton(
                onPressed: () => choose(page.next),
                child: const Text('More properties'),
              ),
            TextButton(
              onPressed: () => choose(null),
              child: const Text('First property page'),
            ),
          ],
        ),
        DropdownButtonFormField<String>(
          initialValue: region,
          decoration: const InputDecoration(labelText: 'Jurisdiction'),
          items: [
            for (final option in item.regions.toSet())
              DropdownMenuItem(value: option, child: Text(option)),
          ],
          onChanged: (v) => setState(() => region = v),
        ),
        TextField(
          controller: name,
          maxLength: 150,
          decoration: const InputDecoration(labelText: 'Your name'),
        ),
        TextField(
          controller: purpose,
          maxLength: 300,
          decoration: const InputDecoration(labelText: 'Purpose of the work'),
        ),
        TextField(
          controller: scope,
          maxLength: 5000,
          minLines: 4,
          maxLines: 10,
          decoration: const InputDecoration(labelText: 'Scope of work'),
        ),
        FilledButton(
          onPressed: property == null ? null : send,
          child: const Text('Send quote request'),
        ),
      ] else if (!busy)
        TextButton(
          onPressed: () => choose(null),
          child: const Text('Reload properties'),
        ),
    ],
  ];
  @override
  Widget build(BuildContext context) => Column(
    children: [
      Expanded(child: body(context)),
      if (MediaQuery.viewInsetsOf(context).bottom == 0)
        TaskGuideBar(tour, workspace.role == 'STAFF'),
    ],
  );
  Widget body(BuildContext context) => advice
      ? workspace.kind == WorkspaceKind.business
            ? _CompanyAdvice(
                widget,
                offering,
                () => setState(() => advice = false),
              )
            : _Advice(widget, offering, () => setState(() => advice = false))
      : showTimeline != null
      ? _PracticeSchedule(
          area: widget,
          history: showTimeline!,
          back: () => setState(() => showTimeline = null),
        )
      : cases
      ? _ServiceFeedback(
          area: widget,
          back: () => setState(() => cases = false),
        )
      : consents
      ? _ReportConsents(
          area: widget,
          back: () => setState(() => consents = false),
        )
      : reports
      ? _DeliveredReports(
          area: widget,
          back: () => setState(() => reports = false),
        )
      : mandates
      ? _Mandates(area: widget, back: () => setState(() => mandates = false))
      : review != null
      ? _QuoteReview(item: review!, area: widget, back: () => reset(true))
      : ListView(
          key: ValueKey([cursor, receipt?.id, offering?.id, form].join('/')),
          padding: const EdgeInsets.all(20),
          children: [
            Text(
              'Professionals',
              style: Theme.of(context).textTheme.displaySmall,
            ),
            Text(workspace.title),
            const SizedBox(height: 18),
            if (busy) const LinearProgressIndicator(),
            if (notice != null)
              Semantics(liveRegion: true, child: Text(notice!)),
            IgnorePointer(
              ignoring: busy,
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: receipt != null
                    ? [
                        const Text('Quote request received'),
                        GuideSpot('request-item', request(receipt!)),
                        TextButton(
                          onPressed: () => reset(true),
                          child: const Text('My quote requests'),
                        ),
                      ]
                    : offering == null
                    ? browse()
                    : details(offering!),
              ),
            ),
          ],
        );
}
