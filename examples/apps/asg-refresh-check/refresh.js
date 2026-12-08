/* refresh.js: the parts of ASG refresh check that need no page, tested with
   node (examples/apps/refresh_test.js): what the AWS command line's answers
   hold, which AMI a refresh puts on the instances, how a refresh's progress is
   told apart from no progress, the console pages, and the report written to
   Confluence. */
(function (root) {
  "use strict";

  // A refresh that is over, in one of these.
  var OVER = ["Successful", "Failed", "Cancelled", "RollbackSuccessful", "RollbackFailed"];
  var GOOD = ["Successful"];

  function isOver(status) { return OVER.indexOf(status) >= 0; }
  function isGood(status) { return GOOD.indexOf(status) >= 0; }

  // The key of a group in the settings: account, region and name.
  function groupKey(g) { return [g.account, g.region, g.asg].join("|"); }

  // ---- what the AWS command line answers ----------------------------------------------

  // The refreshes of describe-instance-refreshes, newest first.
  function refreshesOf(data) {
    var list = (data && data.InstanceRefreshes) || [];
    return list.slice().sort(function (a, b) { return String(b.StartTime || "").localeCompare(String(a.StartTime || "")); });
  }

  // The refresh to watch: the newest one, when it started at or after since
  // (ms; 0 for any). Null when there is none yet.
  function refreshToWatch(data, since) {
    var list = refreshesOf(data);
    if (!list.length) return null;
    var r = list[0];
    if (since && Date.parse(r.StartTime || 0) < since) return null;
    return r;
  }

  // The group of describe-auto-scaling-groups, or null.
  function groupOf(data) {
    var list = (data && data.AutoScalingGroups) || [];
    return list[0] || null;
  }

  // The launch template a refresh puts on the instances: the one it was
  // started with (its desired configuration), else the group's own.
  // {id, name, version}; null when the group is made from a launch
  // configuration, which a refresh check cannot read here.
  function launchTemplateOf(refresh, group) {
    function spec(lt) {
      if (!lt || !(lt.LaunchTemplateId || lt.LaunchTemplateName)) return null;
      return { id: lt.LaunchTemplateId || "", name: lt.LaunchTemplateName || "", version: String(lt.Version || "$Default") };
    }
    function mixed(m) { return m && m.LaunchTemplate && m.LaunchTemplate.LaunchTemplateSpecification; }
    var desired = refresh && refresh.DesiredConfiguration;
    return spec(desired && desired.LaunchTemplate) || spec(mixed(desired && desired.MixedInstancesPolicy)) ||
      spec(group && group.LaunchTemplate) || spec(mixed(group && group.MixedInstancesPolicy));
  }

  // The arguments that name a launch template to the AWS command line.
  function templateArgs(lt) {
    return lt.id ? ["--launch-template-id", lt.id] : ["--launch-template-name", lt.name];
  }

  // The image of describe-launch-template-versions: an AMI ID, or a
  // parameter of Systems Manager that holds one ({parameter}).
  function imageOfTemplate(data) {
    var v = ((data && data.LaunchTemplateVersions) || [])[0];
    var image = v && v.LaunchTemplateData && v.LaunchTemplateData.ImageId;
    if (!image) return null;
    var m = /^resolve:ssm:(.+?)(:\d+)?$/.exec(image);
    if (m) return { parameter: m[1], version: v.VersionNumber };
    return { id: image, version: v.VersionNumber };
  }

  // The AMI of describe-images: {id, name, created}.
  function imageOf(data) {
    var i = ((data && data.Images) || [])[0];
    return i ? { id: i.ImageId, name: i.Name || "", created: i.CreationDate || "" } : null;
  }

  // How far a refresh is, in a line that changes whenever anything moves:
  // its status, how much is done, and each instance's state and template
  // version. Two polls with the same line made no progress.
  function progressOf(refresh, group) {
    var parts = [refresh ? refresh.Status : "-", refresh ? refresh.PercentageComplete || 0 : 0,
      refresh ? refresh.InstancesToUpdate : "-"];
    var instances = ((group && group.Instances) || []).map(function (i) {
      return [i.InstanceId, i.LifecycleState, i.HealthStatus, (i.LaunchTemplate && i.LaunchTemplate.Version) || ""].join(":");
    }).sort();
    return parts.concat(instances).join("|");
  }

  // The group's instances, counted: {total, inService, pending, other}.
  function instancesOf(group) {
    var out = { total: 0, inService: 0, pending: 0, other: 0 };
    ((group && group.Instances) || []).forEach(function (i) {
      out.total++;
      if (i.LifecycleState === "InService") out.inService++;
      else if (/^Pending/.test(i.LifecycleState)) out.pending++;
      else out.other++;
    });
    return out;
  }

  // Whether a refresh made no progress for longer than minutes.
  function stalled(lastChange, now, minutes) {
    return now - lastChange >= minutes * 60000;
  }

  // The signed-in state of an account in aws-auth status: true when its
  // profile is there and has more than five minutes left.
  function signedIn(status, account) {
    return ((status && status.profiles) || []).some(function (p) {
      return p.account === account && p.present && !p.expired &&
        (p.seconds_remaining === undefined || p.seconds_remaining > 300);
    });
  }

  // ---- settings --------------------------------------------------------------------------

  var DEFAULTS = { groups: [], stallMinutes: 10, pollSeconds: 60, startWaitMinutes: 30, limitMinutes: 240,
    consoles: true, assistant: "", confluence: { space: "", parentId: "" }, expected: {} };

  function clamp(n, low, high, fallback) {
    n = Number(n);
    if (!isFinite(n)) return fallback;
    return Math.min(high, Math.max(low, Math.round(n)));
  }

  // The settings as kept, with what is missing filled in and each number
  // within its bounds: no progress for 5 to 60 minutes is a stall.
  function settingsOf(saved) {
    var s = Object.assign({}, DEFAULTS, saved || {});
    s.groups = (Array.isArray(s.groups) ? s.groups : []).filter(function (g) { return g && g.account && g.region && g.asg; })
      .map(function (g) { return { account: String(g.account), region: String(g.region).trim(), asg: String(g.asg).trim() }; });
    s.stallMinutes = clamp(s.stallMinutes, 5, 60, 10);
    s.pollSeconds = clamp(s.pollSeconds, 30, 300, 60);
    s.startWaitMinutes = clamp(s.startWaitMinutes, 0, 180, 30);
    s.limitMinutes = clamp(s.limitMinutes, 15, 720, 240);
    s.confluence = Object.assign({ space: "", parentId: "" }, s.confluence || {});
    s.expected = s.expected && typeof s.expected === "object" ? s.expected : {};
    s.consoles = s.consoles !== false;
    return s;
  }

  var REGION = /^[a-z]{2}(-[a-z]+)+-\d+$/;
  var ASG = /^[\w+=,.@\/-]{1,255}$/;
  function validGroup(g) { return REGION.test(g.region) && ASG.test(g.asg); }

  // ---- the console ----------------------------------------------------------------------

  function consoleHome(region) { return "https://" + region + ".console.aws.amazon.com/ec2/home?region=" + region; }

  // The group's instance refresh, in the EC2 console.
  function refreshPage(g) {
    return consoleHome(g.region) + "#AutoScalingGroupDetails:id=" + encodeURIComponent(g.asg) + ";view=instanceRefresh";
  }

  // The group's instances, in the EC2 console.
  function instancesPage(g) {
    return consoleHome(g.region) + "#Instances:tag:aws:autoscaling:groupName=" + encodeURIComponent(g.asg);
  }

  // ---- the report -------------------------------------------------------------------------

  function escape(text) {
    return String(text === undefined || text === null ? "" : text)
      .replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
  }

  // A file name the attachment goes under: one per group and picture.
  function shotName(g, what) {
    return (g.account + "-" + g.region + "-" + g.asg + "-" + what).replace(/[^\w.-]+/g, "_") + ".png";
  }

  function hk(ms) {
    if (!ms) return "";
    var d = new Date(ms + 8 * 3600000);
    return d.toISOString().slice(0, 16).replace("T", " ");
  }

  // The outcome of one group, in a word for the report.
  function outcomeOf(r) {
    if (r.mismatch) return "AMI differs";
    if (r.problem && !(r.refresh && isOver(r.refresh.Status))) return "Not checked";
    if (!r.refresh) return "No refresh";
    if (isGood(r.refresh.Status)) return "Successful";
    if (isOver(r.refresh.Status)) return r.refresh.Status;
    return r.timedOut ? "Still running" : r.refresh.Status;
  }

  // Whether the run went as it should: every group's refresh succeeded, on
  // the AMI the member confirmed when they confirmed one.
  function runOk(results) {
    return results.length > 0 && results.every(function (r) { return !r.mismatch && r.refresh && isGood(r.refresh.Status); });
  }

  // The page's body, in Confluence's storage format: a table of the groups,
  // the pictures, and what the command line said.
  function reportStorage(run) {
    var rows = run.results.map(function (r) {
      var ami = r.ami || {};
      return "<tr>" + [r.group.account, r.group.region, r.group.asg, outcomeOf(r),
        r.refresh ? r.refresh.InstanceRefreshId : "", ami.id, ami.name,
        r.expected ? r.expected.id : "", hk(r.started), hk(r.ended),
        r.refresh ? (r.refresh.PercentageComplete || 0) + "%" : ""].map(function (c) { return "<td>" + escape(c) + "</td>"; }).join("") + "</tr>";
    }).join("");
    var head = ["Account", "Region", "Auto Scaling group", "Outcome", "Refresh", "AMI ID", "AMI name", "Confirmed AMI",
      "Started (HKT)", "Ended (HKT)", "Done"].map(function (c) { return "<th>" + c + "</th>"; }).join("");
    var out = "<p>" + escape(run.ok ? "Every refresh finished on the planned AMI." : "Not every refresh finished as planned.") +
      " Checked by Spark's ASG refresh check from " + escape(hk(run.started)) + " to " + escape(hk(run.ended)) + " (Hong Kong time).</p>";
    out += "<table><tbody><tr>" + head + "</tr>" + rows + "</tbody></table>";
    run.results.forEach(function (r) {
      out += "<h2>" + escape(r.group.account + " / " + r.group.region + " / " + r.group.asg) + "</h2>";
      if (r.problem) out += "<p>" + escape("Could not be checked: " + r.problem) + "</p>";
      if (r.stalls && r.stalls.length) {
        out += "<p>" + escape("No progress for " + r.stalls.length + " stretch(es) of " + run.stallMinutes + " minutes or more.") + "</p>";
      }
      if (r.analysis) out += "<p><strong>Assistant's analysis:</strong></p><p>" + escape(r.analysis).replace(/\n/g, "<br/>") + "</p>";
      (r.shots || []).forEach(function (name) {
        out += '<p><ac:image ac:width="900"><ri:attachment ri:filename="' + escape(name) + '"/></ac:image></p>';
      });
      if (r.summary) {
        out += '<ac:structured-macro ac:name="code"><ac:plain-text-body><![CDATA[' +
          String(r.summary).replace(/]]>/g, "]]]]><![CDATA[>") + "]]></ac:plain-text-body></ac:structured-macro>";
      }
    });
    return out;
  }

  // The command line's summary of a group, as the report and the assistant read it.
  function cliSummary(r) {
    var lines = [];
    var g = r.group;
    lines.push("aws autoscaling describe-instance-refreshes --auto-scaling-group-name " + g.asg + " --region " + g.region);
    if (r.refresh) {
      lines.push("  " + [r.refresh.InstanceRefreshId, r.refresh.Status, (r.refresh.PercentageComplete || 0) + "%",
        "to update: " + r.refresh.InstancesToUpdate, r.refresh.StatusReason || ""].join("  "));
    } else {
      lines.push("  no refresh");
    }
    if (r.ami) lines.push("AMI " + r.ami.id + " (" + r.ami.name + ")" + (r.template ? ", launch template " + (r.template.name || r.template.id) + " version " + (r.template.resolved || r.template.version) : ""));
    var c = r.instances;
    if (c) lines.push("Instances: " + c.total + " (" + c.inService + " in service, " + c.pending + " pending, " + c.other + " other)");
    (r.history || []).slice(-15).forEach(function (h) { lines.push(hk(h.at) + "  " + h.line); });
    return lines.join("\n");
  }

  // What the assistant is asked when a refresh makes no progress.
  function stallPrompt(r, minutes) {
    var g = r.group;
    return "An Auto Scaling group's instance refresh has made no progress for " + minutes + " minutes.\n\n" +
      "Account " + g.account + ", region " + g.region + ", group " + g.asg + ".\n" +
      "Find out why it waits, from the attached command line output, scaling activities and console pictures; " +
      "you may read more with the AWS connector (describe and list only: change nothing). " +
      "Say what holds it, what to check, and whether it will go on by itself. Reply in the member's language.\n\n" +
      cliSummary(r);
  }

  var api = {
    OVER: OVER, isOver: isOver, isGood: isGood, groupKey: groupKey,
    refreshesOf: refreshesOf, refreshToWatch: refreshToWatch, groupOf: groupOf, launchTemplateOf: launchTemplateOf,
    templateArgs: templateArgs, imageOfTemplate: imageOfTemplate, imageOf: imageOf, progressOf: progressOf,
    instancesOf: instancesOf, stalled: stalled, signedIn: signedIn, settingsOf: settingsOf, validGroup: validGroup,
    refreshPage: refreshPage, instancesPage: instancesPage, shotName: shotName, hk: hk, outcomeOf: outcomeOf,
    runOk: runOk, reportStorage: reportStorage, cliSummary: cliSummary, stallPrompt: stallPrompt, escape: escape,
  };
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.Refresh = api;
})(this);
