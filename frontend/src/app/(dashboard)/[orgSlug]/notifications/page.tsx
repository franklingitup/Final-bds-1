"use client";

import * as React from "react";
import { Bell, Mail, Webhook, Slack, Plus, Trash2, Play, Settings2, Loader2 } from "lucide-react";
import { useOrganization } from "@/providers/organization-provider";
import { PageHeader } from "@/components/shared/page-header";
import { LoadingState } from "@/components/shared/loading-state";
import { ConfirmDialog } from "@/components/shared/confirm-dialog";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { formatRelativeTime } from "@/lib/utils";
import { ChannelType, EventType } from "@/lib/api/notifications";
import {
  useChannels,
  useCreateChannel,
  useDeleteChannel,
  useTestChannel,
  useNotifications,
  usePreferences,
  useUpdatePreference,
} from "@/hooks/use-notifications";

function ChannelTypeIcon({ type }: { type: string }) {
  if (type === ChannelType.EMAIL) return <Mail className="h-4 w-4" />;
  if (type === ChannelType.SLACK) return <Slack className="h-4 w-4" />;
  if (type === ChannelType.WEBHOOK) return <Webhook className="h-4 w-4" />;
  return <Bell className="h-4 w-4" />;
}

function SeverityBadge({ severity }: { severity: string }) {
  const map: Record<string, "default" | "secondary" | "destructive" | "outline"> = {
    critical: "destructive",
    warning: "outline",
    info: "secondary",
  };
  return <Badge variant={map[severity] ?? "secondary"}>{severity}</Badge>;
}

export default function NotificationsPage() {
  const { organization } = useOrganization();
  const orgId = organization?.id ?? "";

  const { data: channelsData, isLoading: channelsLoading } = useChannels(orgId);
  const { data: notifsData, isLoading: notifsLoading } = useNotifications(orgId);
  const { data: prefsData, isLoading: prefsLoading } = usePreferences(orgId);

  const createChannel = useCreateChannel(orgId);
  const deleteChannel = useDeleteChannel(orgId);
  const testChannel = useTestChannel(orgId);
  const updatePreference = useUpdatePreference(orgId);

  // Create-channel dialog state
  const [createOpen, setCreateOpen] = React.useState(false);
  const [channelType, setChannelType] = React.useState<string>(ChannelType.SLACK);
  const [channelName, setChannelName] = React.useState("");
  const [webhookUrl, setWebhookUrl] = React.useState("");
  const [slackWebhook, setSlackWebhook] = React.useState("");
  const [emailHost, setEmailHost] = React.useState("");
  const [emailPort, setEmailPort] = React.useState("587");
  const [emailUser, setEmailUser] = React.useState("");
  const [emailFrom, setEmailFrom] = React.useState("");

  const handleCreateChannel = async () => {
    let config: Record<string, unknown> = {};
    if (channelType === ChannelType.SLACK) {
      config = { webhookUrl: slackWebhook };
    } else if (channelType === ChannelType.WEBHOOK) {
      config = { url: webhookUrl, method: "POST" };
    } else if (channelType === ChannelType.EMAIL) {
      config = {
        smtpHost: emailHost,
        smtpPort: Number(emailPort),
        smtpUser: emailUser,
        fromAddress: emailFrom,
        fromName: "BDS Platform",
        useTLS: true,
      };
    }
    await createChannel.mutateAsync({
      name: channelName,
      channelType,
      config: config as unknown as Parameters<typeof createChannel.mutateAsync>[0]["config"],
    });
    setCreateOpen(false);
    setChannelName(""); setWebhookUrl(""); setSlackWebhook(""); setEmailHost(""); setEmailUser(""); setEmailFrom("");
  };

  return (
    <div className="space-y-6">
      <PageHeader
        title="Notifications"
        description="Configure notification channels, review history, and set preferences"
      />

      <Tabs defaultValue="channels" className="space-y-6">
        <TabsList>
          <TabsTrigger value="channels" className="gap-2">
            <Bell className="h-4 w-4" />
            Channels
          </TabsTrigger>
          <TabsTrigger value="history" className="gap-2">
            <Settings2 className="h-4 w-4" />
            History
          </TabsTrigger>
          <TabsTrigger value="preferences" className="gap-2">
            <Settings2 className="h-4 w-4" />
            Preferences
          </TabsTrigger>
        </TabsList>

        {/* ── Channels ── */}
        <TabsContent value="channels" className="space-y-4">
          <div className="flex justify-end">
            <Button onClick={() => setCreateOpen(true)}>
              <Plus className="mr-2 h-4 w-4" />
              Add Channel
            </Button>
          </div>

          {channelsLoading ? (
            <LoadingState message="Loading channels..." />
          ) : channelsData?.channels && channelsData.channels.length > 0 ? (
            <div className="space-y-3">
              {channelsData.channels.map((ch) => (
                <Card key={ch.id}>
                  <CardHeader className="py-4">
                    <div className="flex items-center justify-between">
                      <div className="flex items-center gap-3">
                        <ChannelTypeIcon type={ch.channelType} />
                        <div>
                          <p className="font-medium">{ch.name}</p>
                          <p className="text-sm text-muted-foreground capitalize">{ch.channelType.replace("_", " ")}</p>
                        </div>
                        {ch.verified ? (
                          <Badge variant="default">Verified</Badge>
                        ) : (
                          <Badge variant="secondary">Unverified</Badge>
                        )}
                        {!ch.enabled && <Badge variant="outline">Disabled</Badge>}
                      </div>
                      <div className="flex items-center gap-2">
                        <Button
                          variant="outline"
                          size="sm"
                          onClick={() => testChannel.mutate(ch.id)}
                          disabled={testChannel.isPending}
                        >
                          {testChannel.isPending ? (
                            <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                          ) : (
                            <Play className="mr-2 h-4 w-4" />
                          )}
                          Test
                        </Button>
                        <ConfirmDialog
                          trigger={
                            <Button variant="ghost" size="sm" className="text-destructive">
                              <Trash2 className="h-4 w-4" />
                            </Button>
                          }
                          title="Delete Channel"
                          description={`Delete channel "${ch.name}"? This cannot be undone.`}
                          confirmLabel="Delete"
                          variant="destructive"
                          onConfirm={() => deleteChannel.mutate(ch.id)}
                        />
                      </div>
                    </div>
                  </CardHeader>
                </Card>
              ))}
            </div>
          ) : (
            <Card>
              <CardContent className="py-12 text-center">
                <Bell className="mx-auto h-10 w-10 text-muted-foreground mb-3" />
                <p className="text-sm text-muted-foreground">
                  No notification channels configured yet.
                </p>
                <Button className="mt-4" onClick={() => setCreateOpen(true)}>
                  <Plus className="mr-2 h-4 w-4" />
                  Add Channel
                </Button>
              </CardContent>
            </Card>
          )}
        </TabsContent>

        {/* ── History ── */}
        <TabsContent value="history" className="space-y-4">
          <Card>
            <CardHeader>
              <CardTitle>Notification History</CardTitle>
              <CardDescription>Recent notifications sent from this organization</CardDescription>
            </CardHeader>
            <CardContent>
              {notifsLoading ? (
                <div className="flex justify-center py-8">
                  <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
                </div>
              ) : notifsData?.notifications && notifsData.notifications.length > 0 ? (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Event</TableHead>
                      <TableHead>Title</TableHead>
                      <TableHead>Severity</TableHead>
                      <TableHead>Status</TableHead>
                      <TableHead>Sent</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {notifsData.notifications.map((n) => (
                      <TableRow key={n.id}>
                        <TableCell className="font-mono text-xs">{n.eventType}</TableCell>
                        <TableCell>{n.title}</TableCell>
                        <TableCell><SeverityBadge severity={n.severity} /></TableCell>
                        <TableCell><Badge variant="outline">{n.status}</Badge></TableCell>
                        <TableCell className="text-muted-foreground text-sm">
                          {formatRelativeTime(n.createdAt)}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              ) : (
                <p className="text-sm text-muted-foreground text-center py-8">
                  No notifications sent yet.
                </p>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        {/* ── Preferences ── */}
        <TabsContent value="preferences" className="space-y-4">
          <Card>
            <CardHeader>
              <CardTitle>Notification Preferences</CardTitle>
              <CardDescription>
                Choose which events trigger notifications and through which channels.
              </CardDescription>
            </CardHeader>
            <CardContent>
              {prefsLoading ? (
                <div className="flex justify-center py-8">
                  <Loader2 className="h-6 w-6 animate-spin text-muted-foreground" />
                </div>
              ) : (
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Event</TableHead>
                      <TableHead className="text-center">Email</TableHead>
                      <TableHead className="text-center">Slack</TableHead>
                      <TableHead className="text-center">Webhook</TableHead>
                      <TableHead className="text-center">In-App</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {Object.values(EventType).map((eventType) => {
                      const pref = prefsData?.preferences?.find((p) => p.eventType === eventType);
                      return (
                        <TableRow key={eventType}>
                          <TableCell className="font-mono text-xs">{eventType}</TableCell>
                          {(["emailEnabled", "slackEnabled", "webhookEnabled", "inAppEnabled"] as const).map((field) => (
                            <TableCell key={field} className="text-center">
                              <button
                                type="button"
                                role="switch"
                                aria-checked={pref?.[field] ?? false}
                                onClick={() =>
                                  updatePreference.mutate({
                                    eventType,
                                    [field]: !(pref?.[field] ?? false),
                                  })
                                }
                                className={`relative inline-flex h-5 w-9 items-center rounded-full transition-colors focus:outline-none ${
                                  (pref?.[field] ?? false) ? "bg-primary" : "bg-muted"
                                }`}
                              >
                                <span
                                  className={`inline-block h-4 w-4 rounded-full bg-white shadow transition-transform ${
                                    (pref?.[field] ?? false) ? "translate-x-5" : "translate-x-0.5"
                                  }`}
                                />
                              </button>
                            </TableCell>
                          ))}
                        </TableRow>
                      );
                    })}
                  </TableBody>
                </Table>
              )}
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>

      {/* Create Channel Dialog */}
      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>Add Notification Channel</DialogTitle>
            <DialogDescription>Connect a channel to receive platform notifications</DialogDescription>
          </DialogHeader>
          <div className="space-y-4 py-2">
            <div className="space-y-1">
              <Label>Channel Name</Label>
              <Input value={channelName} onChange={(e) => setChannelName(e.target.value)} placeholder="My Slack Alerts" />
            </div>
            <div className="space-y-1">
              <Label>Type</Label>
              <Select value={channelType} onValueChange={setChannelType}>
                <SelectTrigger><SelectValue /></SelectTrigger>
                <SelectContent>
                  <SelectItem value={ChannelType.SLACK}>Slack</SelectItem>
                  <SelectItem value={ChannelType.EMAIL}>Email (SMTP)</SelectItem>
                  <SelectItem value={ChannelType.WEBHOOK}>Webhook</SelectItem>
                </SelectContent>
              </Select>
            </div>
            {channelType === ChannelType.SLACK && (
              <div className="space-y-1">
                <Label>Webhook URL</Label>
                <Input value={slackWebhook} onChange={(e) => setSlackWebhook(e.target.value)} placeholder="https://hooks.slack.com/services/..." />
              </div>
            )}
            {channelType === ChannelType.WEBHOOK && (
              <div className="space-y-1">
                <Label>Endpoint URL</Label>
                <Input value={webhookUrl} onChange={(e) => setWebhookUrl(e.target.value)} placeholder="https://example.com/webhook" />
              </div>
            )}
            {channelType === ChannelType.EMAIL && (
              <div className="space-y-3">
                <div className="grid grid-cols-3 gap-2">
                  <div className="col-span-2 space-y-1">
                    <Label>SMTP Host</Label>
                    <Input value={emailHost} onChange={(e) => setEmailHost(e.target.value)} placeholder="smtp.example.com" />
                  </div>
                  <div className="space-y-1">
                    <Label>Port</Label>
                    <Input value={emailPort} onChange={(e) => setEmailPort(e.target.value)} placeholder="587" />
                  </div>
                </div>
                <div className="space-y-1">
                  <Label>SMTP User</Label>
                  <Input value={emailUser} onChange={(e) => setEmailUser(e.target.value)} placeholder="user@example.com" />
                </div>
                <div className="space-y-1">
                  <Label>From Address</Label>
                  <Input value={emailFrom} onChange={(e) => setEmailFrom(e.target.value)} placeholder="alerts@example.com" />
                </div>
              </div>
            )}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setCreateOpen(false)}>Cancel</Button>
            <Button
              onClick={handleCreateChannel}
              disabled={!channelName || createChannel.isPending}
            >
              {createChannel.isPending ? <Loader2 className="mr-2 h-4 w-4 animate-spin" /> : null}
              Add Channel
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
