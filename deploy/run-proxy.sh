#!/bin/sh
exec /opt/sbin/proxy run --headless >> /opt/var/log/proxy.log 2>&1
